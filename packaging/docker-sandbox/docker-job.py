"""Run one Hint job in the guest and stream bounded frames to the core."""

import os
from pathlib import Path
import selectors
import shutil
import stat
import struct
import subprocess
import sys
import time


def frame(channel, kind, data):
    channel.write(struct.pack(">cI", kind, len(data)))
    channel.write(data)
    channel.flush()


def export(channel, directory):
    for base, _, names in os.walk(directory, followlinks=False):
        for name in sorted(names):
            path = Path(base, name)
            mode = path.lstat().st_mode
            if not stat.S_ISREG(mode):
                raise ValueError(f"unsupported output file: {path.name}")
            frame(channel, b"F" if mode & 0o111 else b"f", os.fsencode(path.relative_to(directory)))
            with path.open("rb") as source:
                while data := source.read(65536):
                    frame(channel, b"d", data)
            frame(channel, b"z", b"")


def run(channel):
    source, work, artifacts = map(Path, ("/mnt/hint-input", "/work", "/artifacts"))
    source.mkdir(exist_ok=True)
    subprocess.run(["mount", "-t", "9p", "-o", "ro,trans=virtio,version=9p2000.L", "hintinput", source], check=True)
    shutil.copytree(source, work)
    artifacts.mkdir(mode=0o700)
    script = Path("/sys/firmware/qemu_fw_cfg/by_name/opt/hint/command/raw").read_bytes()
    with subprocess.Popen(
        ["/bin/bash", "-c", script], cwd=work, stdin=subprocess.DEVNULL,
        stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        env={"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": "/root", "HINT_ARTIFACTS": str(artifacts)},
    ) as process, selectors.DefaultSelector() as streams:
        streams.register(process.stdout, selectors.EVENT_READ, b"o")
        streams.register(process.stderr, selectors.EVENT_READ, b"e")
        while streams.get_map():
            for key, _ in streams.select():
                data = os.read(key.fd, 65536)
                if data:
                    frame(channel, key.data, data)
                else:
                    streams.unregister(key.fileobj)
        status = process.wait()
    if status == 0:
        export(channel, artifacts)
    return status if status >= 0 else 128 - status


def main():
    port = Path("/dev/virtio-ports/hint.job")
    for _ in range(100):
        if port.exists():
            break
        time.sleep(0.1)
    with port.open("wb") as channel:
        try:
            status = run(channel)
        except Exception as error:
            frame(channel, b"e", str(error).encode(errors="replace")[:65536])
            status = 1
        frame(channel, b"x", bytes([status]))
    return status


if __name__ == "__main__":
    sys.exit(main())
