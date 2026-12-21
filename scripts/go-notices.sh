#!/bin/sh
set -eu
cat /usr/local/go/LICENSE
go list -m -f '{{if .Version}}{{.Path}} {{.Version}} {{.Dir}}{{end}}' all |
while read -r name version directory; do
  [ -n "$directory" ] || continue
  printf '\n\n%s %s\n' "$name" "$version"
  found=0
  for file in LICENSE LICENSE.txt LICENSE.md COPYING NOTICE; do
    if [ -f "$directory/$file" ]; then cat "$directory/$file"; found=1; fi
  done
  if [ "$found" -eq 0 ]; then echo "Missing notice for $name" >&2; exit 1; fi
done
