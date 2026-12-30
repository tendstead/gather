# Deployment

Gather needs Docker/Compose, PostgreSQL and enough free storage for temporary
processing plus permanent media. The app runs as UID/GID 10001. PostgreSQL uses
its own container user. Profiles are passwordless selectors; all profiles and
shared files are accessible to anyone who can reach Gather.

## Included database

Copy `.env.example` to `.env`, set a long random password and an existing absolute
`LIBRARY_PATH`. URL-encode password characters used in a PostgreSQL URI; using a
random alphanumeric password avoids ambiguity in the included Compose example.
Compose refuses to create an absent library host path. Confirm the actual media
filesystem is mounted before creating its marker:

```sh
# Example paths only; adapt ownership/group permissions to the media mount.
mkdir -p /srv/gather/media
chown 10001:10001 /srv/gather/media
touch /srv/gather/media/.gather-root
docker compose -p gather up -d --build --wait
```

For an existing shared media directory, grant the app UID access through its
existing group/ACL policy instead of recursively changing ownership. Keep the
`.gather-root` file on the mounted filesystem itself. Never create it in the empty
underlying mountpoint: the marker prevents an unavailable mount from becoming a
new empty write destination or mass missing-file report. Distinct root identities
and mount supervision are still the operator's responsibility; a copied marker
alone does not prove the expected external filesystem is mounted.

Open `http://localhost:8080`. `GATHER_BIND` defaults to `127.0.0.1`; change it only
for an intentional trusted-network/proxy setup. Database ports are not published.
The app has a read-only root filesystem, dropped capabilities, no new privileges,
and dedicated writable volumes for `/data`, `/tools`, `/tmp/gather`. A versioned
managed tool is preserved in `/tools`; rebuilds do not erase it. Library mount
permissions remain under your control.

`docker compose -p gather down` preserves volumes. Do not add `-v` unless you
intend to destroy this installation's database, app/tool state and temporary files.

## External PostgreSQL

`compose.external.yaml` is a standalone alternative, not an override of the
included-database file. Set `DATABASE_URL` for a dedicated Gather database and role,
then use:

```sh
docker compose -p gather -f compose.external.yaml up -d --build --wait
```

Use TLS for a database reached across an untrusted network. Allow the role to
create/update its own schema; startup applies versioned migrations. Do not reuse
another app's database, role or schema. Back up before changing versions.

## Configuration

| Variable | Meaning |
| --- | --- |
| `DATABASE_URL` | Dedicated PostgreSQL connection URI |
| `PORT` | App HTTP port; container default 8080 |
| `BIND_ADDR` | Native service defaults to loopback; image listens on all container interfaces |
| `DATA_DIR` | Gather-owned durable application data, default /data |
| `TMP_DIR` | Registered staging/browser artifacts, default /tmp/gather |
| `TOOLS_DIR` | Managed yt-dlp versions and selection, default /tools |
| `LIBRARY_ROOTS` | JSON object of root IDs to absolute container paths, e.g. `{"media":"/library/media"}` |
| `YTDLP_BOOTSTRAP` | Image's reviewed official initial yt-dlp executable |

The supplied files expose one `media` root. To add roots, bind each existing host
mount into the container, create its marker on that filesystem and add its unique
ID/path to `LIBRARY_ROOTS`. Recipes refer to IDs and relative subfolders, not host
paths. Do not set the deterministic `YTDLP_BINARY` test override in production.

`/api/health` reports process liveness; `/api/ready` checks database readiness.
The image's healthcheck calls its own local endpoint through `--healthcheck`.
Inspect `docker compose -p gather logs --tail=100` for startup failures. Avoid
publishing logs that contain private URLs or paths.

## HTTPS and network policy

Run an authenticated HTTPS reverse proxy for remote access. Proxy API/file paths
unchanged, preserve Host and Origin, allow long-running attachment responses and
SSE, and set appropriate upload/request timeouts. Test on actual mobile browsers;
share-target installation and large attachment handoff depend on browser support.
There is no authenticated identity provided by a profile ID or file-link query.

The application validates public HTTP(S) source destinations and routes extractor
HTTP traffic through its validating proxy. FFmpeg/ffprobe direct operations use
local protocol allowlists. This is an application boundary, not a container-level
network sandbox: third-party extractor/runtime behavior requires continued review.
For stronger deployment isolation, enforce an outbound firewall denying loopback,
private/link-local/metadata destinations while permitting required public media
and official tool-update endpoints. Do not advertise arbitrary-network extractor
isolation merely because the included Docker network exists. Internal source
support and authenticated/cookie-restricted sources are outside the baseline.

## Updates

Back up, review release notes and pin the intended image digest in your Compose
configuration before an update. The source-build examples deliberately build the
checked-out commit; they do not track a mutable registry tag automatically.
Recreate only Gather services with Compose and verify readiness/library roots.
Publishing a release never updates an installation.

The runtime yt-dlp updater is separate from repository dependency updates. Its
managed state and rollback stay inside the tool volume. FFmpeg, ffprobe, Python,
Deno, OS libraries and CA certificates update through a reviewed image rebuild;
a yt-dlp-only update cannot fix their incompatibilities. Runtime diagnostics and
`/app/licenses/runtime-inventory.txt` identify the built tool versions. Do not
modify host binaries or another installation's volumes.

Temporary cleanup uses registered lifecycle state, not source-file mtime. Allow
space for active work and monitor pending cleanup; shared media and unknown files
must not be swept by generic age-based temp cleanup. See [recovery](recovery.md)
for a coordinated backup/restore procedure and isolated restore verification.

### Diagnosing failed downloads

Copy the job ID from Jobs and look for the matching `job_id` in the app logs.
New worker failures include the stage, yt-dlp release version when recognized,
a reason code and the subprocess exit code (-1 when unavailable). For example,
`rate_limit` means wait before retrying, while `format` suggests changing the
recipe. These are hints based on tool messages. An unknown reason means no
known pattern matched. Gather checks only the last 16 KiB of stderr in memory
and never logs the raw text. Earlier failures cannot be reclassified.
