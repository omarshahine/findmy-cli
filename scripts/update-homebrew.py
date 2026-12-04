#!/usr/bin/env python3
"""Update exactly one source URL/checksum pair, preserving newer releases."""
import argparse
import re
from pathlib import Path


def version_key(version):
    match = re.fullmatch(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?", version)
    if not match:
        raise ValueError("unsupported release version")
    pre = match[4]
    parts = tuple((0, int(p)) if p.isdigit() else (1, p) for p in (pre or "").split("."))
    return tuple(map(int, match.group(1, 2, 3))), pre is None, parts


def update(path, repository, version, checksum):
    candidate = version_key(version)
    if not re.fullmatch(r"[0-9a-f]{64}", checksum):
        raise ValueError("invalid SHA-256")
    text = path.read_text()
    pattern = re.compile(r'(?m)^(?P<indent>[ \t]*)url "https://github.com/' + re.escape(repository) + r'/archive/refs/tags/v(?P<version>[^"\s]+)\.tar\.gz"[ \t]*\n(?P<shaindent>[ \t]*)sha256 "[0-9a-f]{64}"[ \t]*$')
    matches = list(pattern.finditer(text))
    if len(matches) != 1:
        raise ValueError("expected exactly one adjacent source URL/checksum pair")
    match = matches[0]
    if candidate < version_key(match["version"]):
        print("Skipping older release")
        return False
    replacement = (match["indent"] + 'url "https://github.com/' + repository + '/archive/refs/tags/v' + version + '.tar.gz"\n' + match["shaindent"] + 'sha256 "' + checksum + '"')
    updated = text[:match.start()] + replacement + text[match.end():]
    if updated == text:
        return False
    path.write_text(updated)
    return True


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("path", type=Path)
    parser.add_argument("repository")
    parser.add_argument("version")
    parser.add_argument("checksum")
    args = parser.parse_args()
    update(args.path, args.repository, args.version, args.checksum)
