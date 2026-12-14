#!/usr/bin/env bash
# Build the same universal package for native tests and both desktop archives.
set -euo pipefail

output=${1:?output directory required}
version=${2:-0.0.1}
signer=${3:-}
if [[ $# -gt 3 || ($# -eq 3 && -z $signer) ]]; then exit 2; fi
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
manifest="$(dirname "$0")/seatbelt/Cargo.toml"
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
export CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-"$stage/target"}
mkdir -p "$output" "$stage/root"
cargo test --locked --manifest-path "$manifest"
cargo build --locked --release --manifest-path "$manifest" \
  --target aarch64-apple-darwin --target x86_64-apple-darwin
lipo -create "$CARGO_TARGET_DIR/"{aarch64,x86_64}"-apple-darwin/release/hint-seatbelt" \
  -output "$stage/root/hint-seatbelt"
for arch in arm64 x86_64; do lipo "$stage/root/hint-seatbelt" -verify_arch "$arch"; done

# Preserve notices from the exact crates used for this build.
cargo metadata --locked --format-version 1 --manifest-path "$manifest" | python3 -c '
import json, pathlib, sys
for package in json.load(sys.stdin)["packages"]:
    if package["source"]:
        print(package["name"], package["version"], package["license"])
        for path in sorted(pathlib.Path(package["manifest_path"]).parent.glob("LICENSE*")):
            if path.is_file():
                print(path.read_text())
' > "$stage/root/THIRD-PARTY-NOTICES.txt"

# Release engineers can name an existing Developer ID identity on a trusted host.
# PR tests request no signing credentials.
set -- --root "$stage/root" --ownership recommended \
  --install-location /usr/local/libexec/hint-sandbox/private-job-v1 \
  --identifier com.github.mryush.hint.sandbox --version "$version"
if [[ -n $signer ]]; then
  helper="$stage/root/hint-seatbelt"
  codesign --force --options runtime --timestamp --sign "Developer ID Application: $signer" "$helper"
  codesign --verify --strict --all-architectures "$helper"
  codesign -dv --verbose=4 "$helper" 2>&1 | grep -Fx "Authority=Developer ID Application: $signer"
  set -- "$@" --sign "Developer ID Installer: $signer" --timestamp
fi
package="$stage/hint-sandbox.pkg"
pkgbuild "$@" "$package"
pkgutil --payload-files "$package" | grep -E '(^|/)hint-seatbelt$'
if [[ -n $signer ]]; then
  pkgutil --check-signature "$package" | grep -F "1. Developer ID Installer: $signer"
fi
cp "$package" "$output/hint-sandbox.pkg"
