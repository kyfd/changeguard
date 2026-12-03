#!/usr/bin/env bash
set -euo pipefail

tag="${1:?usage: download-changeguard-gate.sh vX.Y.Z <private-download-directory>}"
directory="${2:?private download directory required}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && "$(uname -sm)" == 'Linux x86_64' ]] || {
  echo 'Expected a vX.Y.Z tag and a Linux/amd64 runner.' >&2
  exit 1
}
version="${tag#v}"
asset="changeguard-gate-${version//./-}-linux-amd64"
base="https://github.com/kyfd/changeguard/releases/download/$tag"
cd -- "$directory"
test ! -e "$asset" && test ! -e "$asset.sha256" && test ! -e changeguard-gate || {
  echo 'Use a clean, private download directory.' >&2
  exit 1
}
umask 077
for file in "$asset" "$asset.sha256"; do
  curl --disable --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
    --output "$file" "$base/$file"
done

# Check a single entry for the expected basename, never paths named by a sidecar.
entry="$(<"$asset.sha256")"
if ! [[ "$entry" =~ ^[0-9a-f]{64}\ \ $asset$ ]]; then
  echo 'Unexpected ChangeGuard checksum record.' >&2
  exit 1
fi
sha256sum --check --strict "$asset.sha256"
chmod 0755 "$asset"
mv -- "$asset" changeguard-gate
