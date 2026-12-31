# Gather

Gather is a self-hosted media downloader and searchable library for manual links,
playlists and subscriptions. It uses yt-dlp and FFmpeg, with PostgreSQL for durable
state. Personal profiles organize recipes, inboxes and notifications; the media
library is shared.

Use **Direct download** for a single link or **Preview items** to select playlist
entries and adjust individual recipes. Gather saves to the server library by
default. Check **Download to this device** for a browser download.

Choose the Music recipe for MP3 audio or Video for the best available video/audio
without a resolution cap. Browser downloads are prepared on the server and handed
to the browser as attachments. Media marked missing stays in history; downloading
it again requires an explicit action. Source support depends on yt-dlp and the
site; restricted or credential-only sources may fail.

Profiles have no passwords and provide no privacy boundary. Run Gather on a
trusted network or behind an authenticated HTTPS proxy.

## Run

Install Docker Engine with Compose, copy `.env.example` to `.env`, set a database
password and an existing library mount, and create `.gather-root` inside that
mounted library. Give UID/GID 10001 permission to write there. Then run:

```sh
docker compose -p gather up -d --build --wait
```

Open `http://localhost:8080`, create a profile and choose a recipe. The default
listener is loopback. See [deployment](docs/deployment.md) for mount identity,
permissions, external PostgreSQL, updates and reverse proxies. The project is
under active development; review the documented operational limits before using
an existing library.

## Links and sharing

Open `/share?url=<encoded URL>` to prefill a link, choose a profile and submit it.
On supported browsers, the installed web app can receive shared URLs. Preparing a
browser attachment still requires server work; closing the page does not promise
a background mobile download.

[API](docs/api.md) · [Backup and recovery](docs/recovery.md) ·
[Development](docs/development.md) · [Security](SECURITY.md) ·
[Contributing](CONTRIBUTING.md) · [Provenance](docs/references.md)

Gather's original code is source-available under [Elastic License 2.0](LICENSE).
Third-party tools and dependencies retain their own licenses; see [NOTICE](NOTICE).

Subscriptions can follow YouTube channels (videos, Shorts or both) and individual
ARD Mediathek seasons. Choose a schedule, what to do with existing episodes, and
whether new items go to your review inbox or download automatically. Site discovery
and downloading use the externally updatable yt-dlp binary.

### Optional private monitoring

Set `TENDSTEAD_METRICS_ADDR` to an explicit loopback or private IP and port
to serve Prometheus metrics at `/metrics` on a separate listener. Leave it
unset to disable instrumentation. Use an address reachable only by the
collector. This endpoint has no authentication. Do not expose it through
the public proxy. Wildcard binds and hostnames are rejected.

The shared Tendstead backend reports Go runtime metrics, active requests,
HTTP status classes and request durations. Routes use registered patterns
when available. Query strings and raw request paths are excluded. Listener
failure logs a warning and leaves the application running.
