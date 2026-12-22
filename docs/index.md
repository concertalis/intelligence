# A semantic graph format for Go codebases

Intelligence is a Go library for teams that need one graph format for a
codebase, shared by every analyzer that produces it and every tool that reads
it. It fixes the node and edge vocabulary, requires evidence on every edge, and
validates a graph before a consumer sees it.

> **Status: v0.2.0.** The library implements the vocabulary, validation,
> redacted content-addressed snapshots, a Go package analyzer, checked examples
> and a conformance package for extractors. Descriptor ingestion, bounded
> queries and architecture rules are added for the next release.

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
- **Descriptor ingestion (unreleased).** `ingest.Load` reads config, console,
  container, http, kernel, libretto, openapi and validator descriptors into one
  graph, keeping producer confidence and reporting a bad source without
  discarding the good ones. `ingest.Merge` combines graphs deterministically
  and links constructors to symbols and packages to declared files only where
  the evidence is unambiguous.
- **Bounded queries (unreleased).** `query.New` indexes a validated snapshot with its coverage. `Overview`, `Dependencies`, `RouteTrace`, `MessageTopology`, `Impact` and `AffectedTests` return items ordered by distance and node ID with the edge that discovered each item. Results repeat the coverage, report depth and size truncation, and page with checksummed cursors bound to the snapshot, coverage, query and options. Defaults are depth 3 and page size 100, with maximums of 32 and 1000 and a visit cap of 10000. Limits: no CLI; staffetta exports no messages yet so message topology is empty; route traces are thin because http descriptors export no handler or security edges; affected tests are candidates unless coverage is complete and every test in the graph is selected.
- **Architecture rules (unreleased).** `rules.Parse` and `rules.LoadFile` load a YAML architecture document of at most 1 MiB with strict fields, validated layers, rules, exemptions and suppressions, required reasons and static overlap detection for layer patterns. `rules.Check` reports pass, violation or unknown per enabled rule: `layer-dependency` cites import `file:line` evidence, `circular-dependency` follows `injects`, `binds` and bundle `references` edges, `message-handler` finds messages without a connected handler, and `global-service`, `constructor-injection` and `route-security` stay unknown because the graph cannot prove them. Suppressed findings stay in the report, unmatched suppressions become warnings, incomplete coverage never passes and `Report.ShouldFail` fails only for an unsuppressed violation.

The graph is not an LLM, an embedding index or a runtime dependency. It is Go AST
and type information plus explicit annotations. Snapshot redaction recognizes
known patterns and cannot promise to find every secret; review a snapshot before
sharing it.

## What it does not do

There is no CLI and no stored index. No message descriptors are ingested yet, so `message-handler` is unknown and message topology is empty; route traces are thin and `route-security` is unknown because http descriptors export no handler or security edges; `global-service` and `constructor-injection` are always unknown; and affected tests are candidates unless the selection is exhaustive.

## Usage

```go
package main

import (
	"fmt"

	"github.com/concertalis/intelligence/analyze"
)

func main() {
	result, err := analyze.Analyze(analyze.Request{Dir: ".", Patterns: []string{"./..."}})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(result.Graph.Nodes), len(result.Graph.Edges), result.Complete())
	for _, analyzeErr := range result.Errors {
		fmt.Println(analyzeErr)
	}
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
