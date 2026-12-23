# Intelligence

**Documentation:** <https://concertalis.github.io/intelligence/> — guides, the public contract ADR and the API reference.

Semantic graph and application analysis library for Go codebases: a typed graph
vocabulary, validation, deterministic content-addressed snapshots and a Go
package analyzer.

## Status

v0.6.0 implements the graph library, descriptor ingestion, bounded queries and
architecture rules:

- **Vocabulary and validation.** The twenty-six node kinds, twenty edge kinds,
  five confidence categories and five problem kinds, with parsers, kind-derived
  ID prefixes, a versioned `Schema` document and `Graph.Validate`.
- **Snapshots and redaction.** `BuildSnapshot` redacts secret-like values,
  orders nodes and edges canonically, records the analysis target and returns a
  SHA-256 content hash. The input graph is not modified.
- **Descriptor ingestion.** `ingest.Load` reads the descriptors of config,
  console, container, http, kernel, libretto, openapi, staffetta and validator
  into one graph, keeping producer confidence and reporting a bad source
  without discarding the good ones. It reads both the `http` graph object with
  `handler` and `permission` nodes and declared route edges and the older
  array of route nodes. It reads the `staffetta` graph object with `message`,
  `event`, `handler`, `DTO` and `symbol` nodes and declared `handles`,
  `accepts`, `returns`, `publishes` and `consumes` edges. A `consumes` edge
  goes from a handler to the message or event its worker reads and carries the
  worker and queue in its evidence; documents without `consumes` edges still
  load. `ingest.Merge` combines graphs with deterministic conflict winners and
  adds declared constructor-to-symbol and handler-to-symbol references and
  inferred package-declaration links only where the evidence is unambiguous.
  It also accepts the full and short spellings of one `symbol:` node without
  a name conflict, keeping the shortest.
- **Go package analysis.** `analyze.Analyze` extracts package, symbol and type
  nodes with source spans and `declares` and `imports` edges, and reports
  missing packages as explicit partial-analysis errors. Setting `Tests` on the
  request also emits a `test` node for each Test, Benchmark, Fuzz and Example
  function in `_test.go` files, declared by the package under test and linked
  to the packages its test files import, without adding test symbols or
  imports to the production graph.
- **Bounded queries.** `query.New` indexes a validated snapshot with its
  coverage. `Overview`, `Dependencies`, `RouteTrace`, `MessageTopology`,
  `Impact` and `AffectedTests` order results by distance and node ID, carry the
  discovering edge, repeat the coverage, name data the graph lacks and page with opaque cursors bound to
  the snapshot, coverage, query and options. Defaults are depth 3 and page size
  100, with maximums of 32 and 1000 and a visit cap of 10000.
- **Architecture rules.** `rules.Parse` and `rules.LoadFile` read a YAML
  architecture document of at most 1 MiB, rejecting unknown fields and rules,
  extra documents, unknown layers, overlapping layer patterns and exemptions or
  suppressions without a reason. `rules.Check` reports pass, violation or
  unknown per enabled rule: `layer-dependency` follows import edges with
  `file:line` evidence, `circular-dependency` follows `injects`, `binds` and
  bundle `references` edges, `message-handler` finds messages and events
  without a connected handler, including an event with no subscriber, and
  `route-security` checks that every route declares a permission: a route with an `authorizes` edge is fine, a route with a
  `handles` edge and no `authorizes` edge is a violation, and a route with
  neither edge is unknown with a reason naming an older `http` export or an
  anonymous handler (`HandlerSymbol` solves the second). A
  `route-security` pass means every route declares a permission, not that
  anything enforces it. `global-service` and `constructor-injection` stay
  unknown because the graph cannot prove them. Suppressed findings stay in the
  report, unmatched suppressions become warnings, incomplete coverage never
  passes, a rule with nothing to check is unknown and `Report.ShouldFail`
  fails only for an unsuppressed violation. Message topology lists the
  publishers, handlers and consumers connected to each `staffetta` message or
  event, with the discovering edge and evidence; consumers come from worker
  `consumes` edges, and `message-handler` still counts only `handles` edges.
- **Conformance checks and examples.** The importable `conformance` package
  checks a graph produced by an extractor, and checked examples run as tests
  for the graph API, `analyze`, `ingest.Load`, `query.Index.Impact`,
  `query.Index.MessageTopology`, `query.Index.AffectedTests`,
  `query.Index.RouteTrace` and `rules.Check`.

## Usage

```go
package main

import (
	"fmt"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/analyze"
	"github.com/concertalis/intelligence/query"
)

func main() {
	result, err := analyze.Analyze(analyze.Request{
		Dir:      ".",
		Patterns: []string{"./..."},
		Tests:    true,
	})
	if err != nil {
		panic(err)
	}
	reasons := make([]string, len(result.Errors))
	for i, analyzeErr := range result.Errors {
		reasons[i] = analyzeErr.Error()
	}
	snapshot, err := intelligence.BuildSnapshot(result.Graph, intelligence.SnapshotMetadata{
		GOOS:   "linux",
		GOARCH: "amd64",
	})
	if err != nil {
		panic(err)
	}
	index, err := query.New(snapshot, query.Coverage{
		Complete: result.Complete(),
		Reasons:  reasons,
	})
	if err != nil {
		panic(err)
	}
	overview, err := index.Overview(query.Options{})
	if err != nil {
		panic(err)
	}
	fmt.Println("nodes", len(snapshot.Graph.Nodes), "edges", len(snapshot.Graph.Edges))
	fmt.Println("coverage complete:", overview.Coverage.Complete)
}
```

Descriptor graphs and analyzed graphs can be combined with `ingest.Merge` before
`BuildSnapshot`. `ingest` and each query are also shown as runnable examples in
their package documentation.

## Public routes

A public route, such as a health check, is a suppression with a reason. The
suppressed finding stays in the report with the reason recorded, and
`ShouldFail` stays false:

```yaml
architecture:
  rules:
    require_explicit_route_security: true
  suppressions:
    - rule: route-security
      package: "route:health.get"
      reason: "public health check"
```

## Unhandled events

`message-handler` treats an event with no subscriber as a violation, just like
a declared message with no handler. When an event is intentionally left for
another service, record it with a suppression and a reason so the finding stays
in the report without failing the check:

```yaml
architecture:
  rules:
    require_handler_for_messages: true
  suppressions:
    - rule: message-handler
      package: "event:users.expired"
      reason: "published for another service"
```

## What it does not do

There is no command line tool, stored index, server or incremental analysis.
Message topology lists consumers only when the graph carries worker
`consumes` edges; a graph without them has no consumers to show.
`global-service` and `constructor-injection` are always unknown because the
graph cannot prove them. A `route-security` pass means every route declares a permission; it does
not prove that anything enforces it. A route with neither a `handles` nor an
`authorizes` edge is unknown unless its handler is named with
`HandlerSymbol`. Affected tests are candidates unless coverage is complete and
the full selection contains every test in the graph. Snapshot redaction
recognizes known patterns and cannot promise to find every secret. Review a
snapshot before sharing it.

## Module and dependencies

```text
github.com/concertalis/intelligence
```

The module requires Go 1.27. It depends on `github.com/concertalis/contracts`
v0.1.0 for shared contract types, `golang.org/x/tools` for
`go/packages` in the `analyze` package, and `go.yaml.in/yaml/v3` for
architecture documents in the `rules` package, with `golang.org/x/mod` and
`golang.org/x/sync` indirect. It uses no `replace` directives and does not
depend on the framework distribution.

## Place in the ecosystem

| | |
|---|---|
| Layer | tooling |
| Umbrella milestone | M1 |
| Ecosystem dependencies | `contracts` |
| Optional adapters | none |
| Used by | `concertalis` |

Starts in M1, matures in M7. Never an LLM or a required runtime dependency.

Every Concertalis component works without the framework distribution, an LLM,
MCP, a network connection or telemetry.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
