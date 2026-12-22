# Intelligence

**Documentation:** <https://concertalis.github.io/intelligence/> — guides, the public contract ADR and the API reference.

Semantic graph and application analysis library for Go codebases: a typed graph
vocabulary, validation, deterministic content-addressed snapshots and a Go
package analyzer.

## Status

v0.2.0 implements the graph library, with descriptor ingestion, bounded
queries and architecture rules added for the next release:

- **Vocabulary and validation.** The twenty-six node kinds, twenty edge kinds,
  five confidence categories and five problem kinds, with parsers, kind-derived
  ID prefixes, a versioned `Schema` document and `Graph.Validate`.
- **Snapshots and redaction.** `BuildSnapshot` redacts secret-like values,
  orders nodes and edges canonically, records the analysis target and returns a
  SHA-256 content hash. The input graph is not modified.
- **Go package analysis.** `analyze.Analyze` extracts package, symbol and type
  nodes with source spans and `declares` and `imports` edges, and reports
  missing packages as explicit partial-analysis errors. Setting `Tests` on the
  request also emits a `test` node for each Test, Benchmark, Fuzz and Example
  function in `_test.go` files, declared by the package under test and linked
  to the packages its test files import, without adding test symbols or
  imports to the production graph.
- **Descriptor ingestion (unreleased).** `ingest.Load` reads the descriptors of
  config, console, container, http, kernel, libretto, openapi and validator
  into one graph, keeping producer confidence and reporting a bad source
  without discarding the good ones. `ingest.Merge` combines graphs with
  deterministic conflict winners and adds declared constructor-to-symbol and
  inferred package-declaration links only where the evidence is unambiguous.
- **Bounded queries (unreleased).** `query.New` indexes a validated snapshot with its coverage. `Overview`, `Dependencies`, `RouteTrace`, `MessageTopology`, `Impact` and `AffectedTests` order results by distance and node ID, carry the discovering edge, repeat the coverage and page with opaque cursors bound to the snapshot, coverage, query and options. Defaults are depth 3 and page size 100, with maximums of 32 and 1000 and a visit cap of 10000. Limits: no CLI; staffetta exports no messages yet so message topology is empty; route traces are thin because http descriptors export no handler or security edges; affected tests are candidates unless coverage is complete and every test in the graph is selected.
- **Architecture rules (unreleased).** `rules.Parse` and `rules.LoadFile` read a YAML architecture document of at most 1 MiB, rejecting unknown fields and rules, extra documents, unknown layers, overlapping layer patterns and exemptions or suppressions without a reason. `rules.Check` reports pass, violation or unknown per enabled rule: `layer-dependency` follows import edges with `file:line` evidence, `circular-dependency` follows `injects`, `binds` and bundle `references` edges, `message-handler` finds messages without a connected handler, and `global-service`, `constructor-injection` and `route-security` stay unknown because the graph cannot prove them. Suppressed findings stay in the report, unmatched suppressions become warnings, incomplete coverage never passes and `Report.ShouldFail` fails only for an unsuppressed violation.
- **Conformance checks and examples.** The importable `conformance` package
  checks a graph produced by an extractor, and checked examples in the package
  documentation run as tests.

## Usage

```go
package main

import (
	"fmt"

	"github.com/concertalis/intelligence"
)

func main() {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "config-key:database.password", Kind: intelligence.NodeConfigKey, Name: "database.password"},
			{ID: "service:example.com/app.UserService", Kind: intelligence.NodeService, Name: "UserService"},
		},
		Edges: []intelligence.Edge{{
			From:       "service:example.com/app.UserService",
			Kind:       intelligence.EdgeReferences,
			To:         "config-key:database.password",
			Confidence: intelligence.Declared,
			Evidence:   "internal/app/service.go:12 loads password=super-secret-value",
		}},
	}
	snapshot, err := intelligence.BuildSnapshot(graph, intelligence.SnapshotMetadata{
		GOOS:   "linux",
		GOARCH: "amd64",
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(snapshot.Hash)
	fmt.Println(snapshot.Graph.Edges[0].Evidence)
}
```

## What it does not do

A command line tool and a stored index are not implemented yet. No message descriptors are ingested yet, so `message-handler` is unknown and message topology is empty; route traces are thin and `route-security` is unknown because http descriptors export no handler or security edges; `global-service` and `constructor-injection` are always unknown; and affected tests are candidates unless the selection is exhaustive. Snapshot redaction recognizes known patterns and cannot promise to find every secret. Review a snapshot before sharing it.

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
