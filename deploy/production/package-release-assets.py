#!/usr/bin/env python3
"""Finish the public assets without changing the assembled server archive.

The Gate CLI is stamped with its source revision by `go build -buildvcs`, so it
must be built from a checkout whose worktree still matches the commit. The
release runner writes build products (npm, pip, python caches) into that same
checkout, and any file Git does not ignore flips `vcs.modified` to true. Assert
the clean state here instead of shipping a CLI that claims to be modified.
"""

import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile


def require_clean_worktree(repository):
    status = subprocess.run(
        ["git", "-C", str(repository), "status", "--porcelain=v1", "--untracked-files=all"],
        check=True, capture_output=True, text=True,
    ).stdout.strip()
    if status:
        raise SystemExit(
            "Gate CLI needs a clean checkout to record its revision; found:\n" + status
        )


def main(tag, directory, server_archive=None, cli_only=False):
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag) or cli_only and server_archive:
        raise SystemExit("release tag must use vX.Y.Z format; CLI-only mode cannot take a server archive")
    version = tag[1:].replace(".", "-")
    directory = Path(directory).resolve(strict=True)
    archive = None
    if not cli_only:
        archive = Path(server_archive).resolve(strict=True) if server_archive else directory / f"changeguard-{version}.tar.gz"
        if not archive.is_file() or not archive.stat().st_size:
            raise SystemExit(f"missing or empty server archive: {archive.name}")

    gate = directory / f"changeguard-gate-{version}-linux-amd64"
    # The release job checks the tagged commit out into a throwaway worktree,
    # because the build checkout itself carries unremovable build products. CI
    # builds in place and passes nothing, so the repository is the default.
    source = os.environ.get("CHANGEGUARD_CLI_WORKTREE") or Path(__file__).resolve().parents[2]
    source = Path(source).resolve(strict=True)
    require_clean_worktree(source)
    with tempfile.TemporaryDirectory(dir=directory) as staging:
        binary = Path(staging) / gate.name
        subprocess.run(
            ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=true", "-ldflags=-s -w",
             "-o", str(binary), "./cmd/changeguard-gate"],
            cwd=source,
            env=dict(os.environ, GOTOOLCHAIN="local", GOPROXY="off", CGO_ENABLED="0",
                     GOOS="linux", GOARCH="amd64", GOAMD64="v1"),
            check=True,
        )
        binary.replace(gate)

    for asset in ([archive] if archive else []) + [gate]:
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
    if len(sys.argv) == 3:
        main(sys.argv[1], sys.argv[2])
    elif len(sys.argv) == 4 and sys.argv[3] == "--cli-only":
        main(sys.argv[1], sys.argv[2], None, True)
    elif len(sys.argv) == 4:
        main(sys.argv[1], sys.argv[2], sys.argv[3])
    else:
        raise SystemExit(f"usage: {sys.argv[0]} <vX.Y.Z> <asset-directory> [server-archive | --cli-only]")
