#!/usr/bin/env python3
"""Build self-contained release archives using Go and the Python standard library."""

import argparse
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
TARGETS = ("linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64")
DOCUMENTS = ("README.md", "README.zh-CN.md", "LICENSE", "CHANGELOG.md", "CONTRIBUTING.md", "SECURITY.md")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True, help="release version, for example v0.2.0")
    parser.add_argument("--output", type=Path, default=ROOT / "dist")
    parser.add_argument("--target", action="append", choices=TARGETS, help="repeat to select targets; default: all six")
    args = parser.parse_args()
    if not re.fullmatch(r"v\d+\.\d+\.\d+(?:[-+][A-Za-z0-9.-]+)?", args.version):
        parser.error("--version must be a v-prefixed semantic version")
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    files = [ROOT / name for name in DOCUMENTS]
    for directory in ("examples", "deploy", "docs"):
        files.extend(sorted(path for path in (ROOT / directory).rglob("*") if path.is_file()))
    checksums = []
    with tempfile.TemporaryDirectory(prefix="lanhub-release-") as temporary:
        for target in dict.fromkeys(args.target or TARGETS):
            goos, goarch = target.split("/")
            binary = Path(temporary) / ("lanhub.exe" if goos == "windows" else "lanhub")
            env = dict(os.environ, GOOS=goos, GOARCH=goarch, CGO_ENABLED="0")
            subprocess.run([
                os.environ.get("GO", "go"), "build", "-trimpath",
                "-ldflags=-s -w -X github.com/cdle/lanhub/internal/app.Version=" + args.version,
                "-o", str(binary), "./cmd/lanhub",
            ], cwd=ROOT, env=env, check=True)
            name = "lanhub-" + args.version + "-" + goos + "-" + goarch
            archive = output / (name + (".zip" if goos == "windows" else ".tar.gz"))
            if goos == "windows":
                with zipfile.ZipFile(archive, "w", compression=zipfile.ZIP_DEFLATED) as bundle:
                    bundle.write(binary, binary.name)
                    for path in files:
                        bundle.write(path, path.relative_to(ROOT).as_posix())
            else:
                with tarfile.open(archive, "w:gz") as bundle:
                    bundle.add(binary, arcname=binary.name)
                    for path in files:
                        bundle.add(path, arcname=path.relative_to(ROOT).as_posix())
            digest = hashlib.sha256(archive.read_bytes()).hexdigest()
            checksums.append(digest + "  " + archive.name + "\n")
            print(archive.name, flush=True)
    (output / "SHA256SUMS").write_text("".join(checksums), encoding="utf-8")


if __name__ == "__main__":
    main()
