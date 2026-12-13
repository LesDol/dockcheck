#!/usr/bin/env bash
set -eu
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
arch=$(dpkg --print-architecture)
mkdir -p "$root/DEBIAN" "$root/usr/bin" dist
CGO_ENABLED=0 GOOS=linux go build -trimpath -o "$root/usr/bin/dockcheck" .
cat >"$root/DEBIAN/control" <<EOF
Package: dockcheck
Version: 0.1.0
Architecture: $arch
Maintainer: DockCheck <dockcheck@example.invalid>
Description: Check TCP container shutdown using Docker or Podman
EOF
dpkg-deb --root-owner-group --build "$root" "dist/dockcheck_0.1.0_$arch.deb"
