#!/bin/sh
set -eu
[ "$(id -u)" -eq 10001 ]
python3 /fixtures/test-ytdlp.py
python3 --version
/opt/gather/yt-dlp --version
deno --version
ffmpeg -version
ffprobe -version
ffmpeg -hide_banner -encoders 2>/dev/null | grep -q libmp3lame
scratch=$(mktemp -d /tmp/gather-tool.XXXXXX)
trap 'rm -rf "$scratch"' EXIT
ffmpeg -v error -f lavfi -i sine=frequency=440:duration=0.25 -c:a libmp3lame -q:a 0 "$scratch/fixture.mp3"
ffprobe -v error -select_streams a:0 -show_entries stream=codec_name -of default=nw=1 "$scratch/fixture.mp3" | grep -q 'codec_name=mp3'
test -s /app/licenses/third-party-notices.txt
test -s /app/licenses/debian-installed.txt
echo 'Non-root runtime, MP3 encode/probe and notice inventory passed.'
