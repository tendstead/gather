#!/usr/bin/env python3
"""Deterministic synthetic yt-dlp protocol fixture. Never makes network requests."""
import json
import os
from pathlib import Path
import subprocess
import sys
from urllib.parse import parse_qs, urlparse

args = sys.argv[1:]
if "--version" in args:
    print("gather-fixture-1")
    raise SystemExit(0)
url = args[-1]
identity = parse_qs(urlparse(url).query).get("v", ["fixture-video"])[0]
item = {
    "id": identity,
    "title": "Fixture " + identity,
    "uploader": "Synthetic artist",
    "artist": "Synthetic artist",
    "track": "Fixture " + identity,
    "duration": 1,
    "extractor_key": "Youtube",
    "webpage_url": url,
    "upload_date": "20200101",
    "filesize": 8192,
}
if "--dump-single-json" in args:
    if "list=" in url and "--no-playlist" not in args:
        item = {"_type": "playlist", "entries": [item, {
            **item, "id": "fixture-second", "title": "Second fixture",
            "webpage_url": "https://www.youtube.com/watch?v=fixture-second"}]}
    print(json.dumps(item))
    raise SystemExit(0)
if identity.startswith("fail-download-"):
    raise SystemExit("ERROR: HTTP Error 429: Too Many Requests Cookie: fixture-secret")
if "--paths" not in args:
    raise SystemExit("Fixture requires a bounded output directory")
directory = Path(args[args.index("--paths") + 1])
directory.mkdir(parents=True, exist_ok=True)
if "--extract-audio" in args:
    target = directory / "media.mp3"
    command = ["ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i",
               "sine=frequency=440:duration=1", "-c:a", "libmp3lame", "-q:a", "0",
               "-metadata", "artist=Synthetic artist", "-metadata", "title=" + item["title"], str(target)]
else:
    target = directory / "media.mkv"
    command = ["ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i",
               "color=c=purple:s=32x32:d=1", "-f", "lavfi", "-i",
               "sine=frequency=440:duration=1", "-c:v", "ffv1", "-c:a", "flac",
               "-shortest", str(target)]
subprocess.run(command, check=True, stdout=subprocess.DEVNULL)
os.utime(target, (1577836800, 1577836800))
print(target)
