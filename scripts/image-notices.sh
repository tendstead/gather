#!/bin/sh
# Runtime tools remain separately executable, under their own licenses.
set -eu
mkdir -p /app/licenses/runtime
wget -qO /app/licenses/runtime/yt-dlp-LICENSE https://raw.githubusercontent.com/yt-dlp/yt-dlp/2026.10.26/LICENSE
wget -qO /app/licenses/runtime/Deno-LICENSE https://raw.githubusercontent.com/denoland/deno/v2.9.8/LICENSE.md
wget -qO /app/licenses/runtime/V8-LICENSE https://raw.githubusercontent.com/denoland/rusty_v8/v150.4.0/LICENSE
wget -qO /app/licenses/runtime/Deno-Cargo.lock https://raw.githubusercontent.com/denoland/deno/v2.9.8/Cargo.lock
# Debian ships per-package notices and common license texts with runtime packages.
cp -a /usr/share/doc /app/licenses/debian-copyright
cp -a /usr/share/common-licenses /app/licenses/common-licenses
cp /var/lib/dpkg/status /app/licenses/debian-installed.txt
{
  echo 'External runtime tools; licenses are independent of Gather.'
  echo 'Debian package sources: https://sources.debian.org/'
  echo 'Debian source archives/build metadata: https://snapshot.debian.org/'
  echo 'Preserve patches and exact build configuration. See docs/references.md.'
  dpkg-query -W -f='${Package} ${Version} ${Architecture}\n'
  ffmpeg -version
  ffmpeg -L
  python3 --version
  deno --version
  /opt/gather/yt-dlp --version
} > /app/licenses/runtime-inventory.txt 2>&1
