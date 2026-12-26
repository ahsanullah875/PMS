#!/usr/bin/env bash
# Build a self-contained Linux release archive in dist/.
# Requires Go 1.26+, GCC and the Fyne system libraries listed in README.md.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

version="$(tr -d '[:space:]' < VERSION)"
if [[ -z "$version" ]]; then
  echo "VERSION is empty" >&2
  exit 1
fi

arch="${GOARCH:-$(go env GOARCH)}"
name="pharmacy-pos-${version}-linux-${arch}"
out="dist/${name}"
rm -rf "$out"
mkdir -p "$out"

go build -trimpath -ldflags "-s -w -X main.version=${version}" -o "${out}/pharmacy-pos" ./cmd/pharmacy-pos
go build -trimpath -ldflags "-s -w" -o "${out}/resetpw" ./tools/resetpw

sed -e 's|@EXEC@|pharmacy-pos|g' -e 's|@ICON@|pharmacy-pos|g' \
  packaging/pharmacy-pos.desktop.in > "${out}/pharmacy-pos.desktop"
cp -r packaging/icons "${out}/icons"
cp README.md LICENSE docs/USER_GUIDE.md "${out}/"

tar -C dist -czf "dist/${name}.tar.gz" "$name"
(
  cd dist
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${name}.tar.gz" > "${name}.tar.gz.sha256"
  else
    shasum -a 256 "${name}.tar.gz" > "${name}.tar.gz.sha256"
  fi
)

echo "Built dist/${name}.tar.gz"
