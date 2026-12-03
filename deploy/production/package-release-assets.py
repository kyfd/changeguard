#!/usr/bin/env python3
"""Finish the public assets without changing the assembled server archive."""

import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile


def main(tag, directory, server_archive=None):
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
        raise SystemExit("release tag must use vX.Y.Z format")
    version = tag[1:].replace(".", "-")
    directory = Path(directory).resolve(strict=True)
    archive = Path(server_archive).resolve(strict=True) if server_archive else directory / f"changeguard-{version}.tar.gz"
    if not archive.is_file() or not archive.stat().st_size:
        raise SystemExit(f"missing or empty server archive: {archive.name}")

    gate = directory / f"changeguard-gate-{version}-linux-amd64"
    repository = Path(__file__).resolve().parents[2]
    with tempfile.TemporaryDirectory(dir=directory) as staging:
        binary = Path(staging) / gate.name
        subprocess.run(
            ["go", "build", "-mod=readonly", "-trimpath", "-ldflags=-s -w",
             "-o", str(binary), "./cmd/changeguard-gate"],
            cwd=repository,
            env=dict(os.environ, GOTOOLCHAIN="local", GOPROXY="off", CGO_ENABLED="0",
                     GOOS="linux", GOARCH="amd64", GOAMD64="v1"),
            check=True,
        )
        binary.replace(gate)

    for asset in (archive, gate):
        digest = hashlib.sha256()
        with asset.open("rb") as handle:
            for chunk in iter(lambda: handle.read(1024 * 1024), b""):
                digest.update(chunk)
        record = f"{digest.hexdigest()}  {asset.name}\n"
        asset.with_name(asset.name + ".sha256").write_bytes(
            record.encode("ascii")
        )
        print(record, end="")


if __name__ == "__main__":
    if len(sys.argv) not in (3, 4):
        raise SystemExit(f"usage: {sys.argv[0]} <vX.Y.Z> <asset-directory> [server-archive]")
    main(*sys.argv[1:])
