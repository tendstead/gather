# Backup and recovery

Back up the dedicated PostgreSQL database and Gather-owned `/data`, `/tools` and
`/tmp/gather` state together. Permanent mounted media has a separate backup owner
and must be coordinated with the same recovery point. A database dump alone is
not a media backup. Preserve permissions, root markers and the association between
root IDs and filesystem paths.

## Consistent backup

Stop Gather to quiesce its workers and HTTP transfers; leave PostgreSQL running.
Use `pg_dump -Fc` from a client compatible with the server version. Archive/copy
the Gather volumes and record the exact app image digest, configuration/schema
version, root IDs and media-backup snapshot reference. Keep credentials in a
separate protected secret backup; never commit the dump or media to Git.

For the included database, this illustrates the database portion only:

```sh
umask 077
mkdir -p backups
docker compose -p gather stop app
docker compose -p gather exec -T db pg_dump -U gather -d gather -Fc > backups/database.dump
# Copy/archive the stopped app's data, tools, temporary and coordinated media.
# Confirm all backup components before restarting the app.
docker compose -p gather start app
```

Named volume identities include the Compose project name. Inspect your own
installation's mounts before copying them; do not guess another project's volume
name. Retain at least one backup from before each app/schema change. Record hashes
and validate the archives. Keep the service stopped if a required component fails.

## Restore into isolation first

1. Create a new dedicated database/role and new Gather data/tool/temp volumes.
   Restore the dump with `pg_restore --exit-on-error`. Never restore over a live
   database or use another application's role/schema.
2. Restore files and permission metadata. Use separate copied media roots with
   their markers; a restore drill must not point at production media. Match root
   IDs/container paths to the restored database history.
3. Start the matching app image on an isolated listener/network. Verify readiness,
   profiles, recipes, notifications and history. Reconcile the restored roots;
   present files should remain readable and known missing files should remain
   missing without automatically scheduling replacements.
4. Compare representative file hashes and downloads, investigate unavailable
   roots and inspect queued/running work before permitting external extraction.
   Test backup restoration before considering an intentional cutover.

Never blindly downgrade a migrated database. Restore the pre-upgrade database and
matching filesystem snapshot with its matching image when rollback requires it.
Keep working originals and replacement journals until recovery is understood.
Do not delete staging/backup files to make the UI look clean after a crash.

## Automated drill

`make recovery-test` creates a random `gather-recovery-*` Compose project. It uses
an in-memory-on-disk temporary PostgreSQL container and dedicated named volumes,
no host ports and no real media. A deterministic yt-dlp protocol fixture generates
two MP3s using real FFmpeg. One registered output is removed, reconciliation marks
it missing, and the runner then stops the app, dumps/restores the database and
copies all app/library volumes. It compares profile/recipe/job/notification/file
records and present-file bytes through HTTP after restart, checks missing history,
and verifies no replacement jobs appeared. Cleanup removes only that generated
project and its volumes on success or failure.

This proves the synthetic local recovery contract, not your installation's backup
scheduler, remote storage durability, all crash timing windows or mobile browser
behavior. Perform a separate drill with sanitized copies of your real backup and
keep failure diagnostics private.
