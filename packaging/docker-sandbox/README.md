# Offline Docker VM for Hint

The experimental Linux x86-64 backend boots a new QEMU/KVM guest for each `bash` call with `runtime: "docker"`.
The guest receives a filtered read-only project, a private writable disk overlay and no virtual network card.
The core host needs QEMU with virtio-9p support, KVM access for the Hint user and space for one filtered project copy.
The guest receives the initial copy read-only and publishes only validated artifacts.
The guest owns its Docker daemon and its kernel, so terminating QEMU also terminates containers that have detached from their CLI process.
The host Docker daemon is unused.

## Preparing the guest

Provision a bootable standalone x86-64 Linux qcow2 image with systemd, Python 3, Bash, Docker Engine and BuildKit.
Use a trusted distribution image and verify its publisher checksum before provisioning.
Size the guest filesystem for the intended build and disable services that wait for network configuration.
The guest kernel needs `qemu_fw_cfg`, `virtio_console` and `9pnet_virtio`.
On the Ubuntu 24.04 cloud image used for acceptance, the matching `linux-modules-extra-$(uname -r)` guest package supplied the missing firmware driver.
Configure those three modules in `/etc/modules-load.d/hint-job.conf` when they are modules.
Install `docker-job.py` at `/usr/local/lib/hint/docker-job.py` and install the service in `/etc/systemd/system/`.
Enable `docker.service` and `hint-docker-job.service` inside the image.
Keep `/work` and `/artifacts` absent in the base image.
During provisioning, import the desired base images into the guest daemon with `docker load`.
Tag the local BusyBox image `busybox:hint-fixture` for the acceptance test.
Shut down the guest cleanly and install the image read-only at `/usr/local/share/hint/sandbox/docker.qcow2` on the core host.
Provision the image without personal Docker configuration, SSH material or registry credentials.

## Running a job

The command runs in a writable copy at `/work` and can use the guest's Docker socket.
Use one shell invocation for builds and tests that share images.
Set a timeout that includes boot and shutdown.
Put result files in `$HINT_ARTIFACTS`.
The core accepts regular files only, with at most 4,096 files and 64 MiB total.
It publishes a new `hint-artifacts` directory in the selected workspace after a successful guest exit.
An existing destination prevents publication.
An interrupted job discards its temporary exports.

```json
{"runtime":"docker","command":"docker build --pull=false --network=none -t fixture . && docker run --rm --network=none fixture > \"$HINT_ARTIFACTS/report.txt\"","timeout":180}
```

With a prepared image, run `HINT_TEST_DOCKER_VM=1 go test -count=1 -run TestDockerVM ./internal/sandbox`.
The fixtures exercise a build from a filtered context, a container run, artifact import and both cancellation and timeout after starting a detached container.
The lifetime checks require the original QEMU process to be reaped and the workspace to contain no partial exports.
A separate unit test interrupts publication during path validation, including the last path before the final rename.
The earlier Linux x86-64 run used QEMU 6.2, KVM and an Ubuntu 24.04 guest running Docker Engine 29.1.3.
This revision still needs a fresh [KVM acceptance run](../../docs/plan/phase-2-memory-mcp.md#asap-backlog--2026-12-13).
