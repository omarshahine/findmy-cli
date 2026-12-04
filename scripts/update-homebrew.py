#!/usr/bin/env python3
"""Update exactly one source URL/checksum pair, preserving newer releases."""
import argparse
import re
from pathlib import Path


def version_key(version):
    match = re.fullmatch(r"([0-9]+(?:\.[0-9]+)*)(?:-([A-Za-z0-9.]+))?", version)
    if not match:
        raise ValueError("unsupported release tag: expected v followed by numeric dot parts and optional -prerelease using letters, digits or dots")
    components = [int(part) for part in match[1].split(".")]
    while len(components) > 1 and components[-1] == 0:
        components.pop()
    pre = match[2]
    parts = tuple((0, int(p)) if p.isascii() and p.isdigit() else (1, p) for p in (pre or "").split("."))
    return tuple(components), pre is None, parts


def primary_url_offset(text):
    resource_indent = None
    offset = 0
    for line in text.splitlines(keepends=True):
        if resource_indent is not None:
            if re.match(re.escape(resource_indent) + r"end\b", line):
                resource_indent = None
        elif resource := re.match(r"([ \t]*)resource\b", line):
            resource_indent = resource[1]
        elif re.match(r"[ \t]*url\b", line):
            return offset
        offset += len(line)
    raise ValueError("primary archive URL/checksum pair is missing")


def update(path, repository, version, checksum):
    candidate = version_key(version)
    if not re.fullmatch(r"[0-9a-f]{64}", checksum):
        raise ValueError("invalid SHA-256")
    text = path.read_text()
    pattern = re.compile(r'(?m)^(?P<indent>[ \t]*)url "https://github.com/' + re.escape(repository) + r'/archive/refs/tags/v(?P<version>[^"\s]*)\.tar\.gz"[ \t]*\n(?P<shaindent>[ \t]*)sha256 "[0-9a-f]{64}"[ \t]*$')
    match = pattern.match(text, primary_url_offset(text))
    if match is None:
        raise ValueError("primary archive URL/checksum pair does not match the expected repository and format")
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
    try:
        update(args.path, args.repository, args.version, args.checksum)
    except ValueError as err:
        parser.error(str(err))
