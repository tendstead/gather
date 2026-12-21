# Development

For a Docker-free loop, install GNU Make, Go matching go.mod, Node 24 and npm and FFmpeg (including ffprobe).
Run `make deps` after cloning or changing dependencies. Use `make fmt` to rewrite
Go and frontend sources. Run `make check-local` for formatting checks, Go vet,
frontend static checks and unit tests. Go tests run one package at a time and
Vitest uses one worker. Database and browser suites stay in `make check`.

For Docker-only development, `make check` installs container dependencies and
runs the full suite. Use `make docker-deps` before individual container targets
and `make docker-fmt` for container formatting. The frontend containers share
`web/node_modules` with the checkout. Run `make deps` again when switching back
to host checks so native npm packages match the host.

The application entrypoint is `cmd/server`; it embeds `cmd/server/static`. The
frontend lives in `web`, builds with `npm run build`, and produces `web/build`.
Docker copies that build into the Go embed directory before compiling. Runtime
external tools are subprocesses, never linked application libraries.

The module remains compatible with Go 1.26.2. Containers use Go 1.26.11 to include
later standard-library fixes and disable implicit toolchain downloads. Tool images
pin Node 24.22.2, Playwright 1.63.0, golangci-lint 2.15.0 and actionlint 1.7.12.
The runtime uses Debian 13, FFmpeg/ffprobe and Python packages from that release,
Deno 2.9.8, and the reviewed official yt-dlp 2026.10.26 Python zipapp. Rebuilding
updates distribution packages; it does not replace an already managed tool volume.

Install Docker/Compose and GNU Make. `make docker-deps` installs locked dependencies in
containers and builds the Go tools image with FFmpeg/ffprobe for real local-media
validation tests. Install pre-commit separately and run `make hooks` to enable local
format/lint hooks. The tools project uses dedicated Gather caches; tests use new
project names and disposable databases, roots and volumes with no host ports.

| Command | Purpose |
| --- | --- |
| `make fmt` / `fmt-check` | Go and frontend formatting |
| `make lint` / `types` / `vet` | Go lint, frontend lint/types, Go vet |
| `make vuln` | govulncheck and npm audit, high/critical npm failures |
| `make test` / `race` | Race-enabled Go tests, frontend units, and runner tests |
| `make service-test` | Real disposable PostgreSQL integration tests |
| `make e2e` | Browser flows against the built image and synthetic downloader |
| `make build` / `tool-test` | Production image, non-root runtime/tool protocol smoke |
| `make recovery-test` | Isolated dump/restore, file-byte and missing-history assertions |
| `make workflow-lint` | GitHub Actions syntax/expression checks |
| `make notices` | Generate browser production dependency notices |
| `make check` / `app-check` | Full gate including dependency installation |
| `make up` / `down` / `logs` | Explicit local deployment lifecycle |

The manual release workflow pins the shared [Tendstead GHCR Action](https://github.com/tendstead/build-tools),
whose CI tests release versioning, retries, and recovery.

Tests never read `.env`: fixture runners pass `--env-file /dev/null`, a generated
Gather project name and `compose.test.yaml`. Ambient database and project settings
cannot redirect their fixed database/mount configuration. Cleanup runs on success,
failure and termination. Avoid interrupting Docker itself while cleanup is running.
`TEST_DATABASE_URL` enables Go database integration tests; fixture Compose sets it
to its own PostgreSQL. Running Go unit tests alone does not prove DB integration.

The service suite includes `TestMountedSeriesDownloadsOnlyNewEpisodes`: it imports
one episode from a sidecar or two from embedded source URLs, adds an automatic
subscription with the initial “all existing” setting, completes two or three new
downloads through the real worker and FFmpeg validation, then recreates the service
and checks again. It asserts no repeat jobs/downloads, unchanged original bytes,
and unchanged physical files after the second poll. PostgreSQL and filesystem
operations are real; the external site/extractor is an offline fixture. This is a
service integration test, separate from browser E2E and opt-in live-source tests.

`YTDLP_BINARY` is a test/developer override. The synthetic executable in
`scripts/fixtures` implements the JSON/path protocol and produces real media with
FFmpeg. It makes no network requests. Its old source timestamp exercises the
separation between source times and temporary-artifact lifecycle times. Never
configure this override in a real installation.

Production packaging collects frontend package notices, Go module/toolchain
notices and a runtime package/tool inventory. Missing package declarations or
Go license files fail packaging. See [provenance](references.md) for redistribution
obligations and source references.

## Manual releases

The Release workflow accepts patch/minor/major on the default branch only. A
read-only verify job checks out the exact dispatch SHA and runs `make app-check`.
Only a dependent publish job receives contents/packages write permissions. It
checks out the same SHA and verifies HEAD before reserving a SemVer annotated tag.
The reservation records run ID, SHA and bump. Concurrent reservations retry; a
rerun of the same workflow keeps its allocation. A new dispatch is a new release
request and can allocate the next version.

The versioned GHCR image records source/revision/version annotations. An existing
tag is reused only if these match; only registry 404 permits a fresh push. Other
registry errors fail closed. Release creation follows the successful image push
and records its digest. A failed release creation can be retried without rebuilding
or changing its version. Do not delete allocation tags after failures, mutate
published version tags, or use a new dispatch to recover the same release.

Publishing does not deploy. Local checks cannot verify hosted token permissions,
registry visibility or the live publish path; the first explicitly authorized
release must exercise these. Review bundled dependency license/source obligations
before redistributing any image.

### Optional live subscription metadata tests

Use only a disposable PostgreSQL database. Set `TEST_DATABASE_URL` and
`GATHER_LIVE_SUBSCRIPTIONS=1`, with an installed yt-dlp on `PATH` and network
access. For YouTube, supply `GATHER_LIVE_CHANNEL_URL` and
`GATHER_LIVE_RECENT_ID`; for ARD supply `GATHER_LIVE_ARD_URL` (a season URL) and
`GATHER_LIVE_ARD_RECENT_URL` (an episode from that season). Run:

```sh
go test ./internal/jobs -run 'TestLive(Youtube|ARD)SubscriptionMetadataOnly' -count=1 -v
```

These tests run real discovery through the production proxy and PostgreSQL poll
path, but never start media workers. Automatic mode queues jobs only. To exercise
new-item handling without waiting for publication, they remove one known ID from
the persisted baseline before another real check. This simulates an older inventory;
it is not evidence of observing a newly published episode. Optional
`GATHER_LIVE_REPORT` writes a local JSON summary. Without explicit opt-in these
tests skip; a missing source URL skips that source's test.
