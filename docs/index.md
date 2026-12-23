# A semantic graph format for Go codebases

Intelligence is a Go library for teams that need one graph format for a
codebase, shared by every analyzer that produces it and every tool that reads
it. It fixes the node and edge vocabulary, requires evidence on every edge, and
validates a graph before a consumer sees it.

> **Status: v0.6.0.** The library implements the vocabulary, validation,
> redacted content-addressed snapshots, descriptor ingestion, a Go package
> analyzer with test selection data, bounded queries, architecture rules, checked
> examples and a conformance package for extractors.

## What it does

- **A fixed vocabulary.** Twenty-six node kinds and twenty edge kinds, so two
  analyses of the same codebase produce graphs that mean the same thing.
- **Evidence on every edge.** An edge without evidence is a bug, not a shortcut.
- **Confidence as a category.** Verified static, declared, observed runtime,
  inferred or unknown — kept apart so a runtime observation never reads as a
  static proof.
- **Validation before publication.** A graph with a duplicate node, an edge to a
  missing node or an unknown kind is rejected before a consumer sees it.
- **Deterministic snapshots.** `BuildSnapshot` orders the graph canonically,
  records the analysis target, redacts secret-like values and returns a SHA-256
  content hash.
- **Go package analysis.** `analyze.Analyze` extracts package, symbol and type
  nodes with source spans and `declares` and `imports` edges, reporting
  missing packages as explicit partial-analysis errors. With `Tests` enabled it
  also emits `test` nodes for Test, Benchmark, Fuzz and Example functions,
  declared by the package under test and linked to packages imported by the
  test files, while keeping test symbols and imports out of the production
  graph.
- **Descriptor ingestion.** `ingest.Load` reads config, console, container,
  http, kernel, libretto, openapi, staffetta and validator descriptors into one
  graph, keeping producer confidence and reporting a bad source without
  discarding the good ones. It reads both the `http` graph object with
  `handler` and `permission` nodes and declared route edges and the older
  array of route nodes. It reads the `staffetta` graph object with `message`,
  `event`, `handler`, `DTO` and `symbol` nodes and declared `handles`,
  `accepts`, `returns`, `publishes` and `consumes` edges. A `consumes` edge
  goes from a handler to the message or event its worker reads and names the
  worker and queue in its evidence; documents without `consumes` edges still
  load. `ingest.Merge` combines graphs deterministically, links constructors
  and handlers to symbols and packages to declared files only where the
  evidence is unambiguous, and accepts the full and short spellings of one
  `symbol:` node while keeping the shortest.
- **Bounded queries.** `query.New` indexes a validated snapshot with its
  coverage. `Overview`, `Dependencies`, `RouteTrace`, `MessageTopology`,
  `Impact` and `AffectedTests` return items ordered by distance and node ID with
  the edge that discovered each item. Results repeat the coverage, name data the graph lacks, report depth
  and size truncation, and page with checksummed cursors bound to the snapshot,
  coverage, query and options. A route trace follows a route to its handler,
  analyzed symbol, package, DTOs and permissions, and stops at the package. A
  message topology lists the publishers, handlers and consumers of each message
  or event with the discovering edge and evidence; consumers come from worker
  `consumes` edges. Impact of a message or its type reaches its consuming
  handlers. Defaults are depth 3 and page size 100, with maximums of 32 and 1000
  and a visit cap of 10000.
- **Architecture rules.** `rules.Parse` and `rules.LoadFile` load a YAML
  architecture document of at most 1 MiB with strict fields, validated layers,
  rules, exemptions and suppressions, required reasons and static overlap
  detection for layer patterns. `rules.Check` reports pass, violation or unknown
  per enabled rule: `layer-dependency` cites import `file:line` evidence,
  `circular-dependency` follows `injects`, `binds` and bundle `references`
  edges, `message-handler` finds messages and events without a connected
  `handles` edge, including an event with no subscriber; `consumes` edges do
  not satisfy it. `route-security` checks that every route declares a
  permission: a route with
  an `authorizes` edge is fine, a route with a `handles` edge and no
  `authorizes` edge is a violation, and a route with neither edge is unknown
  with a reason naming an older `http` export or an anonymous handler
  (`HandlerSymbol` solves the second). A `route-security` pass means every
  route declares a permission, not that anything enforces it. A public route is
  suppressed with a reason, which stays in the report; any finding, including
  an event with no subscriber, can be suppressed the same way. `global-service`
  and `constructor-injection` stay unknown because the graph cannot prove
  them. Suppressed findings stay in the report, unmatched suppressions become
  warnings, incomplete coverage never passes, a rule with nothing to check is
  unknown and `Report.ShouldFail` fails only for an unsuppressed violation.
- **Checked examples.** Runnable examples in the package documentation cover
  the graph API, `analyze`, `ingest.Load`, `query.Index.Impact`,
  `query.Index.MessageTopology`, `query.Index.AffectedTests`,
  `query.Index.RouteTrace` and `rules.Check`, and run as part of the test
  suite.

The graph is not an LLM, an embedding index or a runtime dependency. It is Go AST
and type information plus explicit annotations. Snapshot redaction recognizes
known patterns and cannot promise to find every secret; review a snapshot before
sharing it.

## What it does not do

There is no CLI, stored index, server or incremental analysis. Message
topology lists consumers only when the graph carries worker `consumes` edges; a
graph without them has no consumers to show. `global-service` and
`constructor-injection` are always unknown because the graph cannot prove
them. A `route-security` pass means every route declares a permission; it does
not prove that anything enforces it. A route with neither a `handles` nor an
`authorizes` edge is unknown unless its handler is named with
`HandlerSymbol`. Affected tests are candidates unless coverage is complete and
the full selection contains every test in the graph.

## Usage

Analyze a module with its tests, snapshot the graph, and query the result:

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
		fmt.Println(err)
		return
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
		fmt.Println(err)
		return
	}
	index, err := query.New(snapshot, query.Coverage{
		Complete: result.Complete(),
		Reasons:  reasons,
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	overview, err := index.Overview(query.Options{})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(snapshot.Graph.Nodes), len(snapshot.Graph.Edges), overview.Coverage.Complete)
}
```

Check an architecture document against a snapshot:

```go
package main

import (
	"fmt"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
	"github.com/concertalis/intelligence/rules"
)

func main() {
	config, err := rules.Parse([]byte(`
architecture:
  layers:
    domain:
      packages: ["example.com/app/internal/domain/..."]
      may_depend_on: []
`))
	if err != nil {
		fmt.Println(err)
		return
	}
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "package:example.com/app/internal/domain", Kind: intelligence.NodePackage, Name: "domain"},
		},
	}
	snapshot, err := intelligence.BuildSnapshot(graph, intelligence.SnapshotMetadata{
		GOOS:   "linux",
		GOARCH: "amd64",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	report, err := rules.Check(snapshot, config, query.Coverage{Complete: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, result := range report.Rules {
		fmt.Println(result.Rule, result.Status)
	}
	fmt.Println("should fail:", report.ShouldFail())
}
```

## How an edge earns its place

An edge reaches a consumer only after it can name its evidence, and the evidence
is what fixes its confidence category, so a transitive relationship the analysis
never observed cannot be published as if it were a static fact.

```mermaid
flowchart LR
    Descriptor["Descriptor, generated"] --> Node["Node: ID, Kind, Name"]
    Node --> Edge["Edge: From, Kind, To"]
    Edge --> Evidence["Evidence: file and line, descriptor, observation"]
    Evidence --> Confidence["Confidence: VerifiedStatic, Declared, ObservedRuntime, Inferred, Unknown"]
    Edge --> Validate["Graph.Validate"]
    Confidence --> Validate
```

## Module and dependencies

```text
github.com/concertalis/intelligence
```

The module requires Go 1.27, `github.com/concertalis/contracts` v0.1.0,
`golang.org/x/tools` for `go/packages` in the `analyze` package and
`go.yaml.in/yaml/v3` for architecture documents in the `rules` package, with
`golang.org/x/mod` and `golang.org/x/sync` indirect. It uses no `replace`
directives and does not depend on the framework distribution.

## Development

```bash
xdrun --list
xdrun ci
```

The library has no CLI, so there is no binary to build or package.

## License

BSD-3-Clause. See [LICENSE](https://github.com/concertalis/intelligence/blob/master/LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
