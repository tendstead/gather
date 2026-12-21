# Contributing

Explain the concrete problem and expected behavior before large changes. Keep
changes focused, preserve existing work and add regression coverage for behavior
that can lose media or durable state. Use synthetic fixtures without private
URLs, credentials, cookies or media.

See [development](docs/development.md) for tool versions and checks. Run relevant
checks while iterating, then `make app-check` before proposing a release. Include
commands/results and material limitations in your pull request. UI changes need
mobile/desktop and keyboard verification; API/operations changes need matching
documentation. Do not deploy as part of an ordinary contribution.

Original contributions are accepted under the project's [Elastic License
2.0](LICENSE). Declare copied or adapted material and retain its notices. You
must have authority to contribute it under the applicable terms. Dependency
licenses remain separate; do not assume another Tendstead repository has the
same license.
