# Changelog

All notable changes to Intelligence are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [0.6.0] - 2026-12-23

### Added

- The copied staffetta golden fixture now carries worker `consumes` edges from
  handlers to messages and events, with the worker and queue in the evidence,
  and the sibling comparison still passes. The previous v0.5.0 fixture is kept
  as `ingest/testdata/staffetta-v0.5.0-messages.json` and a test confirms
  documents without `consumes` edges still load.
- The end-to-end staffetta test checks `MessageTopology` consumers with their
  discovering edge and evidence, `Impact` of a message and of its shared type
  reaching the consuming handlers, and that `message-handler` still counts
  only `handles` edges: a message with only a `consumes` edge is still a
  violation.
- `query.ExampleIndex_MessageTopology` shows a consumer with its evidence.

### Changed

- Staffetta ingestion documentation and the ADR now include declared
  `consumes` edges from workers. Message topology lists consumers when those
  edges exist; a graph without them has no consumers to show.
- The staffetta worker consumer design is recorded as a dated, accepted
  amendment to [ADR 0002](docs/adr/0002-ingestion-queries-and-rules.md). The
  loader, query and rule code are unchanged.

## [0.5.0] - 2026-12-22

### Added

- `ingest.ComponentStaffetta` reads the `staffetta` descriptor graph object
  (`schema_version`, `revision`, `nodes`, `edges`) with the same
  graph-document loader and checks as `container` and `console`: schema
  versions, node kinds, ID prefixes, spans, missing edge endpoints, duplicate
  nodes, `null`, trailing data and the 64 MiB limit. The sibling golden fixture
  is copied into `ingest/testdata` and compared with staffetta.
- `ingest.Merge` treats the full `import/path.Func` symbol spelling from
  staffetta and the analyzer's short `Func` or `Receiver.Method` spelling as
  the same `symbol:` node, keeps the shortest name and records no conflict;
  an unrelated name is still a conflict. Merging staffetta publishers with
  analyzed code then yields one node per symbol.
- A checked `query.ExampleIndex_MessageTopology` example and an end-to-end
  test from a `staffetta` document and a small analyzed Go module through
  `MessageTopology`, `Impact` and `message-handler`. A handler symbol reaches
  its message and publishers, a message type reaches its messages and a shared
  `http` route, and a declared message or event with no subscriber is reported
  by `message-handler` and can be suppressed with a reason.

### Changed

- `message-handler` and the queries needed no code change for staffetta: the
  existing `handler:` to `symbol:` linking and message topology traversal
  answer from the declared staffetta edges. Message topology still has no
  `consumes` edges, so consumers stay empty until the worker exports them.
- The staffetta message descriptor design is recorded as a dated, accepted
  amendment to [ADR 0002](docs/adr/0002-ingestion-queries-and-rules.md).

## [0.4.0] - 2026-12-22

### Added

- `ingest.ComponentHTTP` accepts the `http` v0.3.0 graph object
  (`schema_version`, `nodes`, `edges`) as well as the older array of route
  nodes. Only the first non-whitespace JSON token chooses the shape. The object
  gets the same checks as every source (schema versions, kinds, ID prefixes,
  spans, missing endpoints, duplicate nodes, `null`, trailing data and the
  64 MiB limit), and the older array still loads.
- `ingest.Merge` adds a declared `references` edge from a `handler:` node to
  a `symbol:` node with the same text after the colon, as it already does for
  constructors. A route trace then reaches the handler's analyzed symbol and
  package, and impact from a symbol, DTO or permission reaches the routes that
  use it.
- `route-security` now answers from route edges: a route with an `authorizes`
  edge is fine; a route with a `handles` edge and no `authorizes` edge is a
  violation with the route ID in `Package` and the route's file and line as
  evidence; a route with neither edge is unknown with a reason naming an older
  `http` export or an anonymous handler (`HandlerSymbol` solves the second).
  The rule is unknown with no routes, passes only when every route is fine and
  coverage is complete, and reports `violation` with the unknown routes in
  `Reason` when a violation and an unknown route appear together. A public
  route stays recorded as a suppressed finding with its reason. A pass means
  every route declares a permission, not that anything enforces it.
- A checked `rules.ExampleCheck_routeSecurity` example and an updated
  `query.ExampleIndex_RouteTrace` showing the handler, symbol, package, DTOs
  and permission reachable from a route.

### Changed

- `query.RouteTrace` treats a route with a `handles` edge and no
  `authorizes` edge as declaring no permission, which is known; it no longer
  reports missing security data there. A route with neither edge keeps the
  missing-handler and missing-security reasons.
- The `http` route graph, handler linking and route-security design is recorded
  as a dated amendment to [ADR 0002](docs/adr/0002-ingestion-queries-and-rules.md).

### Fixed

- `BuildSnapshot` no longer redacts noun:verb route and permission names such as
  `password:reset`. Two of them, for example `password:reset` and
  `password:change`, became the same ID and the snapshot failed. Other secret
  patterns still apply to these names; a secret written as `password:hunter2` in
  one is no longer removed.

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
- The `query` package: `query.New` validates a snapshot graph and non-empty hash and keeps its coverage. `Overview`, `Dependencies`, `RouteTrace`, `MessageTopology`, `Impact` and `AffectedTests` answer bounded, deterministic questions with depth 3 and 100 items by default (maximums 32 and 1000, visit cap 10000). Items are ordered by distance and node ID, keep the discovering edge and repeat the coverage; route traces, message topology and affected tests add a coverage reason when the graph lacks the data they need. Opaque checksummed cursors are bound to the snapshot, coverage, query, arguments, depth and page size. There is still no CLI, and affected tests are candidates unless coverage is complete and every test in the graph is selected.
- The `rules` package: `Parse` and `LoadFile` read a YAML architecture
  document of at most 1 MiB with strict fields, validated layers, rules,
  exemptions and suppressions, required reasons, and static detection of
  package patterns that match two layers. `Check` reports `pass`,
  `violation` or `unknown` for the enabled rules: `layer-dependency` with
  import `file:line` evidence, `circular-dependency` through `injects` and
  `binds` edges and bundle-to-bundle `references`, `message-handler`, and the
  always-unknown `global-service` and `constructor-injection`;
  `route-security` could not be checked until `http` exported route edges.
  Suppressed findings stay in the report, unmatched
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
