# Changelog

All notable changes to Intelligence are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- The graph schema in the root `intelligence` package: the twenty-six node
  kinds, twenty edge kinds, five confidence categories and five problem kinds
  fixed by ADR 0001, with parsers, kind-derived ID prefixes, a versioned
  `Schema` document and a byte-stable golden JSON schema.
- A cross-check test that the container descriptor golden JSON uses only node
  kinds, edge kinds and confidence categories this schema accepts.
- Deterministic, content-addressed graph snapshots in the root `intelligence`
  package: canonical node and edge ordering, metadata recording build tags,
  GOOS/GOARCH and optional workspace replacements and generated files, SHA-256
  hashing, and redaction of secret-like node and edge values and evidence.
- Additive node metadata on `intelligence.Node` for extractors: schema
  version, source span, module version and revision.
- The `analyze` package: Go package extraction through `go/packages` and
  `go/types`, emitting package, symbol and type nodes with source spans,
  `declares` and `imports` edges, and explicit partial-analysis errors for
  missing packages.

### Changed

- The node ID grammar is recorded in [ADR 0001](docs/adr/0001-public-contract.md):
  `<kind-prefix>:<subject>`, with the prefix derived from the kind literal. The
  illustration and the probe fixtures no longer spell `svc:` or `pkg:`, which the
  derivation does not produce.
- [ADR 0001](docs/adr/0001-public-contract.md) is amended to record the public
  API and behavior added since the v0.1.0 sketch: schema introspection,
  confidence JSON, deterministic snapshots and redaction, extractor node
  metadata, the `analyze` package and the module dependencies.

### Fixed

- Snapshot redaction no longer treats route actions such as
  `/token:refresh`, `/access_token:refresh`, `/my-token:refresh`,
  `/refresh-token:rotate`, `/v1/user-api-key:rotate` or `/v1.token:refresh` as
  secret assignments, so distinct routes keep distinct node IDs and
  `BuildSnapshot` validates. It redacts `=` assignments anywhere
  (`secrets/password=hunter2`, `a/db-password=hunter2`,
  `db.password=hunter2`), colon assignments followed by whitespace even in
  paths (`secrets/password: hunter2`, `a/db-password: hunter2`), underscore-
  prefixed keys (`_password`, `__token`), camelCase keys (`dbPassword`,
  `accessToken`), capital- or digit-prefixed camelCase keywords (`DBPassword`,
  `AWSSecret`, `AWSAPIKey`, `db2Password`) and quoted keys before `:` or `=`
  with or without whitespace (`"secrets/password":"hunter2"`,
  `{"dbPassword":"hunter2"}`, `'token': 'hunter2'`, `"password" = "hunter2"`),
  including double, single and backtick quotes with backslash-escaped
  quotes (`{\"password\":\"hunter2\"}`,
  `{\"dbPassword\": \"hunter2\"}`,
  `{\\\"password\\\":\\\"hunter2\\\"}`, `` `password`: hunter2 ``,
  `` `password`=`hunter2` ``), spaces and compound keywords in quoted keys
  (`"db password":"hunter2"`, `"Secret Key":"hunter2"`,
  `"it's password": "hunter2"`, `"api key":"hunter2"`,
  `"access key":"hunter2"`, `"private key":"hunter2"`, `secret_key=hunter2`,
  `"secret-key": "hunter2"`, `secretKey=hunter2`) and escaped or unterminated
  quoted values (`"password":"hun\"ter2"`, `password="hun\"ter2"`,
  `"password":"hunter2`), while leaving `compassword=x`, `COMPASSWORD=x`,
  `tokenizer=x`, `OAuth`, quoted route map keys (`{"/token":"POST"}`,
  `{\"/token\":\"POST\"}`, `` `/token`: POST ``), `"token count":"5"`,
  `"tokenizer x":"y"` and `field:pkg.DBPassword:json` alone. Redacting an
  already redacted value is a no-op and does not grow or duplicate the
  redaction marker.

## [0.1.0] - 2026-12-03

### Added

- The public contract fixed by [ADR 0001](docs/adr/0001-public-contract.md) and
  compiled by `internal/probe`, so the declared API cannot drift from the
  specification without a failing test.
- The published documentation site and the ecosystem specification reference.

### Notes

- v0.1.0 is a contract release. The importable package holds its documentation
  only; the implementation lands in a later minor version, which may add
  identifiers but cannot remove or change the ones fixed here.

### Added

- Repository skeleton: README, LICENSE (BSD-3-Clause), AGENTS.md, SCAFFOLDING.md.
