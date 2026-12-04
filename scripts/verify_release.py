#!/usr/bin/env python3
"""Verify release checksums, platform binaries, examples, and local document links."""

import argparse
import hashlib
from pathlib import Path, PurePosixPath
import platform
import re
import struct
import subprocess
import tarfile
import tempfile
from urllib.parse import unquote
import zipfile

from release import TARGETS


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, nargs="?", default=Path("dist"))
    parser.add_argument("--target", action="append", choices=TARGETS, help="expected targets; default: all six")
    args = parser.parse_args()
    expected = set(args.target or TARGETS)
    targets, names, versions = set(), set(), set()
    native = {"Darwin": "darwin", "Linux": "linux", "Windows": "windows"}.get(platform.system())
    arch = {"x86_64": "amd64", "AMD64": "amd64", "aarch64": "arm64", "arm64": "arm64"}.get(platform.machine())
    native_target = f"{native}/{arch}"
    for line in (args.directory / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
        digest, name = line.split("  ", 1)
        match = re.fullmatch(r"lanhub-(v\d+\.\d+\.\d+(?:[-+][A-Za-z0-9.-]+)?)-(linux|darwin|windows)-(amd64|arm64)\.(tar\.gz|zip)", name)
        assert match, f"unexpected archive name: {name}"
        version, system, machine, extension = match.groups()
        target = f"{system}/{machine}"
        assert name not in names and target not in targets, f"duplicate archive: {name}"
        names.add(name)
        targets.add(target)
        versions.add(version)
        assert extension == ("zip" if system == "windows" else "tar.gz"), name
        archive = args.directory / name
        assert hashlib.sha256(archive.read_bytes()).hexdigest() == digest, f"checksum mismatch: {name}"
        if extension == "zip":
            with zipfile.ZipFile(archive) as bundle:
                entries = bundle.namelist()
                files = {entry: bundle.read(entry) for entry in entries}
        else:
            with tarfile.open(archive) as bundle:
                members = bundle.getmembers()
                assert all(member.isfile() for member in members), f"unexpected archive member: {name}"
                entries = [member.name for member in members]
                files = {member.name: bundle.extractfile(member).read() for member in members}
                binary_info = bundle.getmember("lanhub")
                assert binary_info.mode & 0o111, f"binary is not executable: {name}"
        assert len(entries) == len(set(entries)), f"duplicate paths: {name}"
        for entry in entries:
            path = PurePosixPath(entry)
            assert not path.is_absolute() and ".." not in path.parts, entry
            assert not any(part.startswith(".") for part in path.parts), entry
        required = {
            "README.md", "README.zh-CN.md", "LICENSE", "CHANGELOG.md", "CONTRIBUTING.md", "SECURITY.md",
            "examples/sites.json", "deploy/lanhub.service", "deploy/lanhub.env.example",
            "docs/deployment.md", "docs/deployment.zh-CN.md", "docs/widgets.md", "docs/widgets.zh-CN.md",
            "docs/images/dashboard-en.png", "docs/images/dashboard-zh-CN.png",
        }
        assert required <= files.keys(), f"missing runtime files in {name}: {required - files.keys()}"
        assert not {"sites.json", "visits.json", "widgets.json"} & files.keys(), f"private runtime data in {name}"
        for filename, content in files.items():
            if not filename.endswith(".md"):
                continue
            for link in re.findall(r"!?\[[^\]]*\]\(([^\s)]+)(?:\s+\"[^\"]*\")?\)", content.decode("utf-8")):
                if re.match(r"(?:[a-z][a-z\d+.-]*:|#)", link, re.I):
                    continue
                # Resolve .. in links without extracting untrusted archive paths.
                parts = []
                for part in (PurePosixPath(filename).parent / unquote(link.split("#")[0])).parts:
                    if part == "..":
                        assert parts, f"link leaves archive: {link}"
                        parts.pop()
                    elif part != ".":
                        parts.append(part)
                assert "/".join(parts) in files, f"broken link in {name}: {filename}: {link}"
        binary_name = "lanhub.exe" if system == "windows" else "lanhub"
        binary = files[binary_name]
        if system == "linux":
            assert binary[:5] == b"\x7fELF\x02" and struct.unpack_from("<H", binary, 18)[0] == (62 if machine == "amd64" else 183), name
        elif system == "darwin":
            assert binary[:4] == b"\xcf\xfa\xed\xfe" and struct.unpack_from("<I", binary, 4)[0] == (0x01000007 if machine == "amd64" else 0x0100000C), name
        else:
            offset = struct.unpack_from("<I", binary, 0x3C)[0]
            assert binary[:2] == b"MZ" and binary[offset:offset + 4] == b"PE\0\0", name
            assert struct.unpack_from("<H", binary, offset + 4)[0] == (0x8664 if machine == "amd64" else 0xAA64), name
        if target == native_target:
            with tempfile.TemporaryDirectory(prefix="lanhub-archive-check-") as temporary:
                directory = Path(temporary)
                program = directory / binary_name
                program.write_bytes(binary)
                program.chmod(0o700)
                config = directory / "sites.json"
                config.write_bytes(files["examples/sites.json"])
                assert subprocess.check_output([str(program), "-version"], text=True).strip() == "LanHub " + version
                subprocess.run([str(program), "-check", "-mcp", "off", "-config", str(config)], check=True, timeout=10)
                assert {path.name for path in directory.iterdir()} == {binary_name, "sites.json"}
        print(f"Verified {name}: checksum, {target} binary, examples, and local links", flush=True)
    assert targets == expected, f"targets: got {targets}, expected {expected}"
    assert len(versions) == 1, f"mixed release versions: {versions}"
    actual_archives = {path.name for path in args.directory.glob("lanhub-*") if path.name.endswith((".tar.gz", ".zip"))}
    assert actual_archives == names, f"archives missing from SHA256SUMS: {actual_archives - names}"


if __name__ == "__main__":
    main()
