"""Supervise a Seatbelt run for the lifetime of the core's private input pipe."""

import select
import sys

from procage import Cage, Policy

mount, command = sys.argv[1:]
try:
    policy = Policy.preset("agent_workspace", 3, workspace=mount)
    with Cage(policy).spawn(
        ["/bin/bash", "-c", command],
        cwd=mount,
        env={"PATH": "/usr/bin:/bin:/usr/sbin:/sbin"},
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
