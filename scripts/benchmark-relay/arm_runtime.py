"""One Linux ARM64 runtime policy for the offline amd64 benchmark images."""

import json
import os
from pathlib import Path
import platform
import subprocess

JAVA = {"token-auth-websocket", "maven-slf4j-conflict", "okhttp-trailers-crash"}
TASKS = JAVA | {"mlflow-register", "breast-cancer-mlflow", "reproducibility-and-envsetup"}
LIBS = "/lib/aarch64-linux-gnu"
LOADER = "/lib/ld-linux-aarch64.so.1"
SYSTEM_PATH = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"


class RuntimeMismatch(RuntimeError):
    """The proposed or running container differs from qualification."""


class UnsafeIsolation(RuntimeMismatch):
    """Stop all model traffic when container isolation cannot be trusted."""


def specification(task, stage, arm=None):
    """Return read-only binds and required environment for one task and client."""
    if arm not in (None, "v043", "dev", "oc"):
        raise RuntimeMismatch("unknown client")
    if not task:
        raise RuntimeMismatch("missing task identity")
    mounts, env = {}, {}
    if task in TASKS or arm == "oc":
        directory = stage + ("/verify/batch9/armlibs" if task in TASKS else "/clients/arm64-runtime")
        mounts = {LIBS: directory, LOADER: directory + "/ld-linux-aarch64.so.1"}
    if task in JAVA:
        env = {"JAVA_HOME": "/opt/jdk", "PATH": "/opt/jdk/bin:/opt/gradle/gradle-8.5/bin:" + SYSTEM_PATH}
    elif task == "reproducibility-and-envsetup":
        env["PATH"] = "/opt/mlpython/bin:" + SYSTEM_PATH
    return mounts, env


def flags(task, stage, arm=None):
    mounts, env = specification(task, stage, arm)
    args = []
    for dest, source in mounts.items():
        args.extend(["-v", f"{source}:{dest}:ro"])
    for name, value in env.items():
        args.extend(["-e", f"{name}={value}"])
    return args


def audit_flags(proof, task, stage, arm):
    """Check client mounts only in attestations that recorded them."""
    # The original launcher recorded task flags before adding OpenCode binds.
    if "task" not in proof:
        expected = flags(task, stage)
    else:
        if proof["task"] != task:
            raise RuntimeMismatch(f"{task}: attestation task differs")
        expected = flags(task, stage, arm)
    if proof.get("runtime_flags") != expected:
        raise RuntimeMismatch(f"{task}: attested runtime flags differ for {arm}")


def check_elf(path, label):
    """Read only the ELF identity and machine fields on the Docker host."""
    if not path.is_file() or not os.access(path, os.X_OK):
        raise RuntimeMismatch(f"{label}: missing or not executable")
    with path.open("rb") as stream:
        header = stream.read(20)
    # ELF64, little endian, EM_AARCH64.
    if header[:6] != b"\x7fELF\x02\x01" or header[18:20] != b"\xb7\x00":
        raise RuntimeMismatch(f"{label}: expected ARM64 ELF")


def prepare(cfg, docker):
    """Reject missing task flags before Docker can create missing bind sources."""
    task, stage, arm = cfg.get("task"), cfg["stage"], cfg["arm"]
    mounts, env = specification(task, stage, arm)
    expected = flags(task, stage, arm)
    supplied = cfg.get("runtime_flags") or []
    if supplied != expected:
        for i in range(0, len(expected), 2):
            if supplied[i:i + 2] != expected[i:i + 2]:
                dependency = expected[i + 1].split("=", 1)[0]
                raise RuntimeMismatch(f"{task}: expected {dependency}")
        raise RuntimeMismatch(f"{task}: unexpected runtime flags")
    if platform.machine() != "aarch64":
        raise RuntimeMismatch("host architecture: expected aarch64")
    image = cfg["id"]
    try:
        actual = docker("image", "inspect", "--format", "{{.Id}} {{.Os}} {{.Architecture}}", image)
    except subprocess.CalledProcessError as exc:
        raise RuntimeMismatch(f"{task}: unavailable image {image}") from exc
    if actual != image + " linux amd64":
        raise RuntimeMismatch(f"{task}: expected pinned linux/amd64 image {image}")
    if LIBS in mounts:
        if not Path(mounts[LIBS]).is_dir():
            raise RuntimeMismatch(f"{task}: missing {LIBS} source")
        check_elf(Path(mounts[LOADER]), LOADER)
    if arm is None and "client" in cfg:
        raise RuntimeMismatch("missing client arm")
    if arm is not None:
        mounts["/bench-client"] = stage + "/clients/" + cfg["client"]
        mounts["/bench-relay"] = stage + ("/relay-stream-v1" if cfg.get("streaming") else "/relay")
        for dest in ("/bench-client", "/bench-relay"):
            check_elf(Path(mounts[dest]), dest)
            expected.extend(["-v", f"{mounts[dest]}:{dest}:ro"])
    return expected, mounts, env


def verify(image, inspection, mounts, env):
    """Check Docker's effective runtime before client setup or model admission."""
    if inspection["Image"] != image:
        raise RuntimeMismatch("container image differs from pinned image")
    binds = {m["Destination"]: m for m in inspection["Mounts"] if m["Type"] == "bind"}
    for dest, source in mounts.items():
        m = binds.get(dest)
        if m and (m["Source"] != source or m["RW"]):
            raise UnsafeIsolation(f"expected read-only bind {source} at {dest}")
        if not m:
            raise RuntimeMismatch(f"expected read-only bind {source} at {dest}")
    if binds.keys() != mounts.keys():
        raise UnsafeIsolation("unexpected bind mount")
    actual = dict(item.split("=", 1) for item in inspection["Config"]["Env"] if "=" in item)
    for name, value in env.items():
        if actual.get(name) != value:
            raise RuntimeMismatch(f"container environment differs for {name}")


def launch(cfg, docker, options):
    """The caller owns cleanup even when inspection fails after creation."""
    args, mounts, env = prepare(cfg, docker)
    cid = docker("run", *options, *args, cfg["id"], "sh", "-c", "sleep infinity")
    inspection = json.loads(docker("inspect", cid))[0]
    verify(cfg["id"], inspection, mounts, env)
    return cid, inspection


def qualify(cfg, task, image, stage):
    """Match the controller's pinned image before sending a setup request."""
    if cfg["id"] != image:
        raise RuntimeMismatch(f"expected pinned image {image}")
    cfg.update(task=task, runtime_flags=flags(task, stage, cfg["arm"]))


def checked_setup(cfg, task, image, stage, folder, invoke):
    """Keep local and remote qualification failures in the trial evidence."""
    phase = "controller"
    try:
        qualify(cfg, task, image, stage)
        phase = "executor"
        proof = json.loads(invoke((json.dumps(cfg) + "\n").encode()))
        if not isinstance(proof, dict):
            raise RuntimeError("Invalid runtime setup response")
        if "runtime_mismatch" in proof:
            if proof.get("unsafe"):
                raise UnsafeIsolation(proof["runtime_mismatch"])
            raise RuntimeMismatch(proof["runtime_mismatch"])
        if not proof.get("container"):
            raise RuntimeError("Missing runtime setup attestation")
        return proof
    except RuntimeMismatch as error:
        record = dict(task=task, phase=phase, error=str(error))
        path = folder / "setup-error.json"
        tmp = path.with_suffix(".tmp")
        tmp.write_text(json.dumps(record, indent=2) + "\n")
        tmp.replace(path)
        raise
