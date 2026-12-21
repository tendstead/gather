#!/bin/sh
# This fixture cannot select an external database or existing media mount.
set -eu
scratch=$(mktemp -d "${TMPDIR:-/tmp}/gather-recovery.XXXXXX")
project="gather-recovery-$(basename "$scratch" | tr '[:upper:].' '[:lower:]-')-$$"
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
compose build app restore-app
compose up -d --wait app
compose run --rm -T probe node /app/scripts/recovery.mjs seed > "$scratch/seed.json"
compose exec -T app python3 /fixtures/remove-missing.py < "$scratch/seed.json"
compose run --rm -T probe node /app/scripts/recovery.mjs capture < "$scratch/seed.json" > "$scratch/expected.json"
# Quiesce writers, then back up the dedicated database and every Gather volume.
compose stop app
compose exec -T db pg_dump -U gather_fixture -d gather_fixture -Fc > "$scratch/database.dump"
for path in data tools tmp/gather library/media; do
  name=$(echo "$path" | tr / _)
  mkdir "$scratch/$name"
  compose cp "app:/$path/." "$scratch/$name/"
done
compose exec -T db createdb -U gather_fixture restored
compose exec -T db pg_restore -U gather_fixture -d restored --exit-on-error < "$scratch/database.dump"
compose create restore-app
for path in data tools tmp/gather library/media; do
  name=$(echo "$path" | tr / _)
  compose cp "$scratch/$name/." "restore-app:/$path/"
done
# The runtime drops every capability. Only this offline fixture maintenance
# command needs ownership changes and traversal of the restored private temp root.
compose run --rm --no-deps --cap-add CHOWN --cap-add DAC_OVERRIDE -u 0 --entrypoint sh restore-app -ec 'chown -R 10001:10001 /data /tools /tmp/gather /library/media'
compose start --wait restore-app
compose run --rm -T -e BASE_URL=http://restore-app:8080 probe node /app/scripts/recovery.mjs verify < "$scratch/expected.json"
