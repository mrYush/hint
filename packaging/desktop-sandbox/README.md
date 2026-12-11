# Optional desktop shell

Run the installation commands from the same Hint checkout as the core.
The mount helper serves a single job over inherited pipes.
Only the core opens project files and checks them against the active session grant.
Install the helper on the machine that runs the core, including for attached clients.

## macOS on Apple silicon

Install macFUSE 5 with its FSKit backend on macOS 15.4 or newer and enable the macFUSE file system extension if macOS asks.
Install the Xcode command line tools, Go from `go.mod` and Python 3.11 or newer.
The installer builds the mount helper and installs a hash-pinned procage wheel into a dedicated virtual environment.

```sh
brew install --cask macfuse
sh packaging/desktop-sandbox/install-macos.sh
hint sandbox status
```

The supervisor uses the offline `agent_workspace` Seatbelt policy on the mounted view and ends its descendants when the core closes the job.
The pinned upstream wheel is for Apple silicon.
[macFUSE backends](https://github.com/macfuse/macfuse/wiki/FUSE-Backends) · [procage 0.8.0](https://pypi.org/project/procage/0.8.0/)

## Windows

Install WinFsp 2.2 and Go from `go.mod`, then build the helper in an elevated PowerShell.

```powershell
.\packaging\desktop-sandbox\install-windows.ps1
hint sandbox status
```

Each call needs a free drive letter.
Hint creates a fresh less privileged AppContainer without network capabilities and gives its SID access to the filtered WinFsp drive.
The mount helper supplies the low integrity label and the job-specific ACL through the native WinFsp security callbacks.
The host project keeps its original ACL.
The command and its descendants inherit the core's kill-on-close Job Object.
[WinFsp installer](https://github.com/winfsp/winfsp/releases/tag/v2.2) · [AppContainer process creation](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer)

## Acceptance

Run the required native fixtures after installation.

```sh
HINT_TEST_NATIVE_SHELL=required go test -count=1 -v -timeout=3m -run '^TestNativeShellAcceptance$' ./cmd/hint
```

In PowerShell set `$env:HINT_TEST_NATIVE_SHELL = 'required'` before the same Go command.
The [workflow](../../.github/workflows/desktop-shell.yml) checks refusal before installation and exercises the installed backend through an attached client.
