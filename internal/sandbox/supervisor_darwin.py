"""Supervise a Seatbelt run for the lifetime of the core's private input pipe."""

import select
import sys
import tempfile
from pathlib import Path

from procage import Cage, Policy

mount, command = sys.argv[1:]
try:
    policy = Policy.preset("agent_workspace", 3, workspace=mount)
    with tempfile.TemporaryDirectory(prefix="hint-shell-scratch-") as directory:
        scratch = str(Path(directory).resolve())
        with Cage(policy).spawn(
            ["/bin/bash", "-c", command],
            cwd=mount,
            grants={"tmpdir": scratch},
            env={"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "TMPDIR": scratch, "HOME": scratch},
            stdout="inherit",
            stderr="inherit",
        ) as run:
            while run.poll() is None:
                if select.select([sys.stdin], [], [], 0.05)[0]:
                    run.kill()
                    break
            status = run.wait()
except Exception as error:
    print(f"sandbox unavailable: {error}", file=sys.stderr)
    sys.exit(1)
sys.exit(status if status >= 0 else 128 - status)
