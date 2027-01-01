"""Portable controls for admission to the ARM64 benchmark host."""

import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import arm_runtime as runtime


MLFLOW = "breast-cancer-mlflow"
ORDINARY = "csv-json-jsonl-merger"


class RuntimeTest(unittest.TestCase):
    def setUp(self):
        self.stage = self.enterContext(tempfile.TemporaryDirectory())
        self.enterContext(patch("arm_runtime.platform.machine", return_value="aarch64"))
        for name in ("clients/hint", "clients/opencode", "relay", "relay-stream-v1",
                     "verify/batch9/armlibs/ld-linux-aarch64.so.1",
                     "clients/arm64-runtime/ld-linux-aarch64.so.1"):
            path = Path(self.stage, name)
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b"\x7fELF\x02\x01" + bytes(12) + b"\xb7\x00")
            path.chmod(0o700)
        self.image = "sha256:fixture linux amd64"
        self.reserved = Mock()
        self.edit = lambda inspection: None

    def config(self, task=MLFLOW, arm="dev"):
        cfg = dict(task=task, arm=arm, stage=self.stage, id="sha256:fixture",
                   runtime_flags=runtime.flags(task, self.stage, arm))
        if arm:
            cfg.update(client="opencode" if arm == "oc" else "hint", streaming=True)
        return cfg

    def docker(self, command, *args):
        if command == "image":
            self.assertEqual(args[-1], "sha256:fixture")
            return self.image
        if command == "run":
            self.assertEqual(args[0], "--network=none")
            host = dict(NetworkMode="none", Privileged=False, CapAdd=[], PidMode="",
                        NanoCpus=2_000_000_000, Memory=4_294_967_296, PidsLimit=384,
                        CapDrop=["NET_RAW", "NET_ADMIN"])
            self.container = dict(Image=args[-4], Mounts=[], Config={"Env": []},
                                  HostConfig=host, NetworkSettings={"Networks": {"none": {}}})
            for flag, value in zip(args[1:-4:2], args[2:-4:2]):
                if flag == "-v":
                    src, dst, mode = value.split(":")
                    self.container["Mounts"].append(dict(Type="bind", Source=src,
                                                         Destination=dst, RW=mode != "ro"))
                else:
                    self.assertEqual(flag, "-e")
                    self.container["Config"]["Env"].append(value)
            return "container"
        if command == "exec":
            return "lo"
        self.assertEqual((command, args), ("inspect", ("container",)))
        self.edit(self.container)
        return json.dumps([self.container])

    def admit(self, cfg):
        _, info = runtime.launch(cfg, self.docker, ["--network=none"])
        self.reserved()
        return {m["Destination"]: m["Source"] for m in info["Mounts"]}

    def reject(self, cfg, reason):
        with self.assertRaisesRegex(runtime.RuntimeMismatch, reason):
            self.admit(cfg)
        self.reserved.assert_not_called()

    def test_reference_and_three_clients(self):
        for arm in (None, "v043", "dev", "oc"):
            with self.subTest(arm=arm):
                mounts = self.admit(self.config(arm=arm))
                libs = self.stage + "/verify/batch9/armlibs"
                self.assertEqual(mounts[runtime.LIBS], libs)
                self.assertEqual(mounts[runtime.LOADER], libs + "/ld-linux-aarch64.so.1")
                if arm:
                    self.assertEqual(mounts["/bench-relay"], self.stage + "/relay-stream-v1")
                self.assertTrue(all(not m["RW"] for m in self.container["Mounts"]))

    def test_ordinary_task(self):
        cfg = self.config(ORDINARY)
        cfg["streaming"] = False
        self.assertEqual(self.admit(cfg), {"/bench-client": self.stage + "/clients/hint",
                                           "/bench-relay": self.stage + "/relay"})
        self.assertEqual(self.admit(self.config(ORDINARY, "oc"))[runtime.LIBS],
                         self.stage + "/clients/arm64-runtime")

    def test_missing_flags_never_start_container(self):
        for arm in ("v043", "dev", "oc"):
            cfg = self.config(arm=arm)
            del cfg["runtime_flags"]
            self.reject(cfg, runtime.LIBS)
        self.reject(dict(self.config(), runtime_flags=runtime.flags(ORDINARY, self.stage, "oc")),
                    "batch9/armlibs")
        self.reject(dict(self.config(), task=None), "task identity")
        self.assertFalse(hasattr(self, "container"))

    def test_host_image_and_executables(self):
        with patch("arm_runtime.platform.machine", return_value="x86_64"):
            self.reject(self.config(), "host architecture")
        for image in ("sha256:other linux amd64", "sha256:fixture linux arm64"):
            self.image = image
            self.reject(self.config(), "pinned")
        self.image = "sha256:fixture linux amd64"
        for name, label in (("clients/hint", "bench-client"), ("relay-stream-v1", "bench-relay"),
                            ("verify/batch9/armlibs/ld-linux-aarch64.so.1", runtime.LOADER)):
            path = Path(self.stage, name)
            original = path.read_bytes()
            path.write_bytes(original[:18] + b"\x3e\x00")
            self.reject(self.config(), label)
            path.write_bytes(original)
        path.unlink()
        self.reject(self.config(), "missing or not executable")
        self.assertFalse(hasattr(self, "container"))

    def test_effective_runtime_drift(self):
        for edit, reason in (
            (lambda i: i.update(Image="other"), "image"),
            (lambda i: i["Mounts"].pop(1), runtime.LOADER),
            (lambda i: i["Mounts"][0].update(RW=True), runtime.LIBS),
            (lambda i: i["Mounts"][0].update(Source="/other"), runtime.LIBS),
            (lambda i: i["Mounts"].pop(), "bench-relay"),
        ):
            self.edit = edit
            self.reject(self.config(), reason)

    def test_isolation_takes_priority_over_missing_dependency(self):
        for edit in (
            lambda i: i["Mounts"].append(dict(Type="bind", Destination="/extra",
                                             Source="/other", RW=True)),
            lambda i: i["Mounts"][-1].update(RW=True),
            lambda i: i["HostConfig"].update(NetworkMode="bridge"),
        ):
            with self.subTest(edit=edit):
                def combined(inspection):
                    inspection["Mounts"].pop(0)
                    edit(inspection)

                self.edit = combined
                with self.assertRaises(runtime.UnsafeIsolation):
                    self.admit(self.config())
                self.reserved.assert_not_called()

    def test_task_environment(self):
        for task, key in (("token-auth-websocket", "JAVA_HOME"), ("reproducibility-and-envsetup", "PATH")):
            cfg = self.config(task)
            self.assertTrue(any(value.startswith(key + "=") for value in cfg["runtime_flags"]))
            self.edit = lambda i: i["Config"]["Env"].append(key + "=/wrong")
            self.reject(cfg, key)

    def setup_trial(self, cfg, invoke):
        proof = runtime.checked_setup(cfg, MLFLOW, "sha256:fixture", self.stage,
                                      Path(self.stage), invoke)
        self.reserved()
        return proof

    def test_controller_rejects_image_before_ssh(self):
        invoke = Mock()
        with self.assertRaisesRegex(runtime.RuntimeMismatch, "pinned image"):
            self.setup_trial(dict(self.config(), id="wrong-image"), invoke)
        invoke.assert_not_called()
        self.reserved.assert_not_called()
        record = json.loads(Path(self.stage, "setup-error.json").read_text())
        self.assertEqual(record, dict(task=MLFLOW, phase="controller",
                                      error="expected pinned image sha256:fixture"))

    def test_executor_reports_missing_mount_before_reservation(self):
        def invoke(data):
            cfg = json.loads(data)
            del cfg["runtime_flags"]
            try:
                runtime.launch(cfg, self.docker, ["--network=none"])
            except runtime.RuntimeMismatch as error:
                return json.dumps(dict(runtime_mismatch=str(error)))
            self.fail("unqualified setup passed")

        for arm in (None, "v043", "dev", "oc"):
            with self.subTest(arm=arm):
                with self.assertRaisesRegex(runtime.RuntimeMismatch, runtime.LIBS):
                    self.setup_trial(self.config(arm=arm), invoke)
                record = json.loads(Path(self.stage, "setup-error.json").read_text())
                self.assertEqual((record["task"], record["phase"]), (MLFLOW, "executor"))
                self.assertIn("batch9/armlibs", record["error"])
                self.assertIn(runtime.LIBS, record["error"])
                self.assertFalse(hasattr(self, "container"))
                self.reserved.assert_not_called()

    def test_transport_error_is_not_runtime_evidence(self):
        for invoke in (Mock(side_effect=RuntimeError("Runtime mismatch: private stderr")),
                       Mock(return_value=b"{}")):
            with self.assertRaises(RuntimeError):
                self.setup_trial(self.config(), invoke)
            self.reserved.assert_not_called()
            self.assertFalse(Path(self.stage, "setup-error.json").exists())

    def test_setup_preserves_attestation(self):
        cfg = self.config()
        del cfg["runtime_flags"]
        invoke = Mock(return_value=b'{"container":"checked"}')
        self.assertEqual(self.setup_trial(cfg, invoke), {"container": "checked"})
        sent = json.loads(invoke.call_args.args[0])
        self.assertEqual(sent["runtime_flags"], runtime.flags(MLFLOW, self.stage, "dev"))
        self.reserved.assert_called_once()
        self.assertFalse(Path(self.stage, "setup-error.json").exists())

    def test_audit_opencode_attestations(self):
        for task in ("hydra-debug-slurm-mode", "bloom-filter-cache-penetration-prevention",
                     "amuse-install"):
            with self.subTest(task=task):
                legacy = dict(arm="oc", runtime_flags=[])
                runtime.audit_flags(legacy, task, self.stage, "oc")
                runtime.audit_flags(self.config(task, "oc"), task, self.stage, "oc")
                with self.assertRaisesRegex(runtime.RuntimeMismatch, "runtime flags"):
                    runtime.audit_flags(dict(legacy, task=task), task, self.stage, "oc")

    def test_audit_requires_task_mounts_in_both_formats(self):
        for arm in ("dev", "v043", "oc"):
            for legacy in (False, True):
                with self.subTest(arm=arm, legacy=legacy):
                    proof = self.config(MLFLOW, arm)
                    if legacy:
                        del proof["task"]
                    runtime.audit_flags(proof, MLFLOW, self.stage, arm)
                    proof["runtime_flags"] = []
                    with self.assertRaisesRegex(runtime.RuntimeMismatch, "runtime flags"):
                        runtime.audit_flags(proof, MLFLOW, self.stage, arm)

    def test_audit_rejects_mismatched_task_even_with_identical_flags(self):
        for task in (None, "", "mlflow-register"):
            with self.subTest(task=task):
                proof = dict(self.config(), task=task)
                with self.assertRaisesRegex(runtime.RuntimeMismatch, "attestation task"):
                    runtime.audit_flags(proof, MLFLOW, self.stage, "dev")
