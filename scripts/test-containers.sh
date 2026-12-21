#!/bin/sh
# Project identity is generated here; ambient production Compose settings are ignored.
set -eu
mode=${1:?usage: test-containers.sh service|e2e}
shift
case "$mode" in service|e2e) ;; *) echo "Invalid fixture mode" >&2; exit 2 ;; esac
scratch=$(mktemp -d "${TMPDIR:-/tmp}/gather-test.XXXXXX")
project="gather-test-$(basename "$scratch" | tr '[:upper:].' '[:lower:]-')-$$"
compose() { docker compose --env-file /dev/null -p "$project" -f compose.test.yaml "$@"; }
cleanup() {
  status=$?
  trap - EXIT
  compose down -v --remove-orphans || status=1
  rm -rf "$scratch"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
compose config --quiet
if [ "$mode" = service ]; then
  compose run --rm service
else
  compose build app
  compose run --rm browser npm run test:e2e -- "$@"
fi
