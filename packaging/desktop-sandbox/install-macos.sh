#!/bin/sh
# Build the optional helper from this checkout and install it outside the workspace.
set -eu
dest=/usr/local/libexec/hint-sandbox
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
CGO_ENABLED=1 go build -tags hint_mount -o "$build/hint-shell-mount" ./cmd/hint-shell-mount
python3 -I -m venv --without-pip --copies "$build/venv"
packages=$("$build/venv/bin/python3" -I -c 'import sysconfig; print(sysconfig.get_path("purelib"))')
python3 -I -m pip install --only-binary=:all: --no-deps --require-hashes --target "$packages" -r packaging/desktop-sandbox/requirements-macos.txt
sudo install -d -o root -g wheel -m 755 "$dest/venv"
sudo install -o root -g wheel -m 755 "$build/hint-shell-mount" "$dest/hint-shell-mount"
sudo /bin/cp -R "$build/venv/." "$dest/venv/"
