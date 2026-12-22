# Changelog

All notable changes to Intelligence are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [0.3.0] - 2026-12-22

### Added

- The `ingest` package: loads the descriptor documents of config, console,
  container, http, kernel, libretto, openapi and validator into intelligence
  graphs without importing component packages. It checks document and node
  schema versions, node kinds, ID prefixes and spans; keeps producer
  confidence; rewrites libretto IDs and edge endpoints; turns kernel `requires`
  into declared `references` edges; and merges graphs deterministically with
  empty-field fills, conflict errors and fixed edge winners. Merge adds
  declared constructor-to-symbol references and inferred package `declares`
  edges only where the directory match is unique and paths use the same form.
- The `analyze` package gains `Request.Tests`. When it is true, the analyzer
  loads test packages and emits a `test` node for each Test, Benchmark, Fuzz
  and Example function in `_test.go` files, declared by the package under test
  and linked by `references` edges to every package imported by the test
  package's `_test.go` files. Test files add no production `imports` edges or
  symbol and type nodes; with `Tests` false the output is unchanged.
- The `query` package: `query.New` validates a snapshot graph and non-empty hash and keeps its coverage. `Overview`, `Dependencies`, `RouteTrace`, `MessageTopology`, `Impact` and `AffectedTests` answer bounded, deterministic questions with depth 3 and 100 items by default (maximums 32 and 1000, visit cap 10000). Items are ordered by distance and node ID, keep the discovering edge and repeat the coverage; route traces, message topology and affected tests add a coverage reason when the graph lacks the data they need. Opaque checksummed cursors are bound to the snapshot, coverage, query, arguments, depth and page size. There is still no CLI, staffetta exports no messages yet, route traces are thin because http descriptors export no handler or security edges, and affected tests are candidates unless coverage is complete and every test in the graph is selected.
- The `rules` package: `Parse` and `LoadFile` read a YAML architecture
  document of at most 1 MiB with strict fields, validated layers, rules,
  exemptions and suppressions, required reasons, and static detection of
  package patterns that match two layers. `Check` reports `pass`,
  `violation` or `unknown` for the enabled rules: `layer-dependency` with
  import `file:line` evidence, `circular-dependency` through `injects` and
  `binds` edges and bundle-to-bundle `references`, `message-handler`, and the
  always-unknown `global-service`, `constructor-injection` and
  `route-security`. Suppressed findings stay in the report, unmatched
  suppressions become warnings, incomplete coverage never passes, a rule with
  nothing to check is unknown, a violation still names what was not checked, and an
  analyzed package outside every layer makes `layer-dependency` unknown.
  `Report.ShouldFail` fails only for a violation with an unsuppressed finding.
  Adds the `go.yaml.in/yaml/v3` dependency, imported only by `rules`.
- Checked runnable examples for `ingest.Load`, `query.Index.Impact`,
  `query.Index.AffectedTests`, `query.Index.RouteTrace` and `rules.Check`, run
  as tests and shown in the package documentation.

## [0.2.0] - 2026-12-22

### Added

- The graph schema in the root `intelligence` package: the twenty-six node
  kinds, twenty edge kinds, five confidence categories and five problem kinds,
  with parsers, kind-derived ID prefixes, a versioned `Schema` document and a
  byte-stable golden JSON schema.
- Deterministic, content-addressed graph snapshots in the root `intelligence`
  package: canonical node and edge ordering, metadata recording build tags,
  GOOS/GOARCH and optional workspace replacements and generated files, SHA-256
  hashing, and redaction of secret-like values.
- Additive node metadata on `intelligence.Node` for extractors: schema version,
  source span, module version and revision.
- The `analyze` package: Go package extraction through `go/packages` and
  `go/types`, emitting package, symbol and type nodes with source spans,
  `declares` and `imports` edges, and explicit partial-analysis errors for
  missing packages.
- Checked runnable examples for the public graph and `analyze` APIs.
- The `conformance` package: reusable checks extractor authors run against a
  graph for validation, kind-prefixed node IDs, snapshot determinism under
  shuffling, secret redaction and framework-free modules.

### Changed

- The node ID grammar is recorded in [ADR 0001](docs/adr/0001-public-contract.md):
  `<kind-prefix>:<subject>`, with the prefix derived from the kind literal.
- [ADR 0001](docs/adr/0001-public-contract.md) is amended to record the public
  API and behavior added since the v0.1.0 sketch: schema introspection,
  confidence JSON, deterministic snapshots and redaction, extractor node
  metadata, the `analyze` package and the module dependencies.

### Fixed

- Snapshot redaction recognizes known secret patterns, including quoted,
  escaped, backtick and spaced assignments, compound key names, and escaped or
  unterminated quoted values, while preserving route actions such as
  `/token:refresh` and other non-secret text. It cannot promise to find every
  secret. Details are in [ADR 0001](docs/adr/0001-public-contract.md).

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
