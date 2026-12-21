# Security

Profiles have no authentication. Anyone with access to the application can select
another profile and access shared media. Use a trusted network or an authenticated
HTTPS reverse proxy. Do not expose the service directly to the public Internet.

Report a vulnerability through the repository's private GitHub security advisory
form when available. Avoid posting private media, credentials or an exploit
against a real installation in a public issue. Include the affected commit/image,
a synthetic reproduction and the expected impact.

Use supported images and review dependency updates. Keep dedicated database and
media permissions; back up before changing versions. Request-origin checks and
profile ownership are application safeguards, not substitutes for authentication.
External extractor behavior changes independently; review the downloader egress
limits in [deployment](docs/deployment.md) when deciding what network to allow.
There is no promised security maintenance window for old development builds.
