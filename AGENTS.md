# Gather contributor guidance

Gather is an independent Go/PostgreSQL service with an embedded static
Svelte/TypeScript frontend. Public interfaces are documented in `docs/api.md`;
operations and verification are in `docs/development.md` and `docs/deployment.md`.
Keep those documents usable from a fresh clone.

- Preserve existing work. Do not change sibling repositories, user libraries,
  production databases or running deployments without explicit authorization.
- Use only disposable Gather resources for tests. Run `make app-check` for the
  full gate; `make service-test`, `make e2e` and `make recovery-test` generate
  isolated Compose projects and delete their own volumes.
- Keep the README user-facing; put contributor detail in `docs/development.md`.
- Keep UI mobile-first, with purple theme tokens, simple outline icons and
  accessible icon-only mobile navigation. Keep English/German labels reactive.
- Profiles are organization, not authentication. Check ownership for personal
  resources and preserve shared library history.
- Never silently redownload missing outputs, overwrite unrelated files, remove
  old media before a replacement validates, or treat a disconnected mount as
  an empty healthy directory. Preserve the `.gather-root` availability boundary.
- Use argument arrays for subprocesses. Constrain URLs, redirects, paths and
  external tool configuration. Do not allow arbitrary yt-dlp flags or code in
  recipes, source metadata, sidecars or templates.
- Cover changes to durable work, deduplication, filesystem replacement, mount
  loss and expiry with meaningful regression tests. Keep tests deterministic;
  network media tests require an explicit bounded opt-in.
- Original material is Elastic-2.0. Retain dependency notices and explicit
  provenance for reused material. Do not copy GPL application code into the
  original Gather implementation.
- Do not commit local planning notes, private source metadata, media, secrets,
  actual host paths or deployment-specific settings.
- A successful build is not a deployment. Do not push, publish or deploy unless
  the user requests it; manual release dispatch publishes but never deploys.
