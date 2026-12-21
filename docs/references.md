# Provenance and third-party distribution

Original Gather implementation is independently authored for this project under
unmodified [Elastic License 2.0](../LICENSE), copied from the copyright owner's
Roadbook checkout. This is source-available licensing. It does not relicense any
external dependency or another Tendstead project.

The release workflow uses the commit-pinned [Tendstead GHCR Action](https://github.com/tendstead/build-tools),
including the publishing recovery changes from [Vision Bill PR #22](https://github.com/tendstead/vision-bill/pull/22).
Gather's original scripts came from the user-owned release tooling at [Tendstead Roadbook
99ca1fb2c47591b5af8c3067529b477f991eec21](https://github.com/tendstead/roadbook/tree/99ca1fb2c47591b5af8c3067529b477f991eec21/scripts).
Roadbook records their earlier origin in [shopping-list at
fbcc0ca71ae93507b3f07ecff8d4312a32df2a8c](https://github.com/tendstead/shopping-list/commit/fbcc0ca71ae93507b3f07ecff8d4312a32df2a8c).
Recorded authorship is Alexander Heinecke; explicit user authorization is the
basis for reuse under Elastic-2.0. Workflow/Compose/check organization follows
those projects' operational patterns with Gather-specific independent code.
The weekly Dependabot policy is copied unchanged from the authorized user-owned
shopping-list configuration. No legacy downloader application code was copied.

The Elastic license's upstream text is [Elastic's unmodified ELv2
text](https://raw.githubusercontent.com/elastic/elasticsearch/main/licenses/ELASTIC-LICENSE-2.0.txt).
The original app LICENSE/NOTICE ship in the image. Browser build output includes
`license.txt` and `third-party-notices.txt`; the server build appends Go dependency
and toolchain notices. Runtime third-party inventory/notices live under
`/app/licenses`. The frontend uses published `@tendstead/ui`; its own license and
all transitive notices are retained independently. A version-checked installation
patch adds translated shell labels to @tendstead/ui 0.1.1; the modified package
retains its MIT license and original notices.

## Runtime inventory

- [Go](https://go.dev/LICENSE) and [Node](https://github.com/nodejs/node/blob/main/LICENSE)
  are build toolchains; Go's runtime/toolchain license is included with the binary.
- [yt-dlp](https://github.com/yt-dlp/yt-dlp/tree/2026.10.26) is a separate official
  Python zipapp, pinned initially to 2026.10.26 and its SHA-256
  `e51e69e89489f199530f13d32a4342da3ddb2cf34842f364603a066db05afbf3`.
  Its [license](https://github.com/yt-dlp/yt-dlp/blob/2026.10.26/LICENSE) is preserved.
  Managed runtime updates are independent of this bootstrap pin.
- [Deno 2.9.8](https://github.com/denoland/deno/tree/v2.9.8) is copied from its
  official image; its license and third-party attribution ship separately.
- Debian packages supply FFmpeg/ffprobe, Python, CA certificates, timezone data
  and their shared-library dependencies. Exact package metadata, including source package/version
  declarations, is copied from `/var/lib/dpkg/status` into
  the image; `runtime-inventory.txt` records executable versions/configuration.
- FFmpeg's Debian build enables GPL features and includes libmp3lame MP3 encoding.
  Its separate executable distribution retains its GPL terms; the installed
  package copyright file and full common license texts are preserved. Running an
  external executable does not turn its own license into Gather's license.

## Redistribution obligations

Do not label the complete image Elastic-2.0. Inventory declarations supplement
license texts; they do not replace applicable notice/source obligations. A
publisher redistributing GPL or other source-requiring components must arrange
corresponding source availability, including distribution patches and build
configuration, under their licenses. A generic upstream homepage is not a source
offer. Before publishing an image, retain the exact package inventory and provide
the corresponding sources by an applicable compliant distribution method.

The matching source packages and Debian patches are available from [Debian
Sources](https://sources.debian.org/) and [Debian Snapshot](https://snapshot.debian.org/).
Resolve the exact source package version recorded in the installed package
metadata, including Debian revisions. The build retains all installed Debian
copyright files/common licenses and package identities, but does not bundle all
corresponding source archives. Source fulfillment remains a release-operator
responsibility. Deno's MIT license, pinned V8 BSD license and Cargo lock inventory
are retained; a full binary-component notice/source audit is still necessary
before a redistributable release.

Upgrading OS packages, changing build flags or switching tool distributions
requires a fresh license/inventory review. Runtime-managed yt-dlp updates must also
retain their own notices/source metadata where required; the image inventory
identifies only its initial bootstrap and fixed toolchain.
