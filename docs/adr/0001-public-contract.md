# ADR 0001: The intelligence public contract

- **Status:** Accepted
- **Date:** 2026-12-02
- **Deciders:** Phillarmonic Software
- **Scope:** the v0.1.0 public API of `github.com/concertalis/intelligence`
- **Sources:** ecosystem specification §12, §12.1, §12.2, §12.3; ADR 0003

## Context

Specification §12 makes intelligence a standalone analysis library: Go AST and
type information, package and module resolution, generated descriptors, Libretto
semantics and explicit annotations. It is not an LLM, an embedding index or a
required runtime dependency, and a runtime observation may enrich a graph but must
stay distinct from a static fact.

Section 12.1 then fixes the vocabulary: twenty-six node kinds, twenty edge kinds,
a stable qualified ID, kind, schema version, source span, module version and
revision per node, and evidence plus a confidence category per edge. It adds two
rules that decide this ADR: "Avoid invented transitive relationships", and support
for partial analysis with explicit errors and missing packages.

The rest of section 12 — queries, the local index, incremental invalidation,
architecture enforcement — is analysis machinery. v0.1.0 publishes the vocabulary
and the validation, because every producer and consumer of a graph has to agree on
those first. A graph format that changes after four components emit graphs is the
expensive kind of change.

## Decision

### 1. The vocabulary is typed

A node kind and an edge kind are typed strings with a constant per name from
§12.1, not free-form text:

```go
Node{ID: "service:app.UserService", Kind: NodeService, Name: "UserService"}
Edge{From: "route:GET /users", Kind: EdgeHandles, To: "service:app.UserService",
	Confidence: VerifiedStatic, Evidence: "internal/user/routes.go:12"}
```

An ID is `<kind-prefix>:<subject>`. The prefix is the node kind literal lowercased
with spaces replaced by `-`, so `NodeService` is `service:`, `NodeDTO` is `dto:`
and `NodeConfigKey` is `config-key:`. The subject belongs to the producer and is
used verbatim: `route:GET /users` keeps its space and `service:app.UserService`
keeps its capital `U`. Container ADR 0003 §4 fixes the grammar in full, including
why the subject cannot be a `contracts.QualifiedID`; the four packages that emit
descriptors today follow it. v0.1.0 records the rule and validates uniqueness, and
the extractor enforces it when it starts minting IDs.

A kind outside the list is rejected by `ParseNodeKind` and `ParseEdgeKind`, so a
producer cannot invent a relationship name and quietly widen the contract.

### 2. Evidence is mandatory

Every edge carries evidence: a file and line, a descriptor, a generated
fingerprint, or a recorded observation. `Graph.Validate` rejects an edge with an
empty evidence string. That is how "avoid invented transitive relationships" stops
being advice: an inferred edge must say it is inferred and say why, and a
transitive edge the analysis did not observe has nothing to cite.

### 3. Confidence is a category, not a score

`VerifiedStatic`, `Declared`, `ObservedRuntime`, `Inferred`, `Unknown`. The
numeric values exist for storage and parsing; comparison between them is not
meaningful, and the API offers no ordering helper, because "declared is better
than inferred" is a policy a query makes, not a rule the vocabulary should bake
in. A runtime observation never becomes a static fact: it keeps its category.

### 4. Validation is a pass over the whole graph

`Graph.Validate` reports duplicate node IDs, unknown kinds, edges whose endpoints
are missing, unknown confidence and missing evidence, all in one pass, ordered by
kind then subject. It returns nil for a graph a consumer may read.

Nodes in v0.1.0 carry an ID, a kind and a name. The specification's schema version,
source span, module version and revision arrive with the extractor, which is the
first thing that can fill them; adding empty fields now would record "unknown" as
if it were a fact.

### 5. API sketch for v0.1.0

```go
package intelligence

type NodeKind string

const (
	NodePackage, NodeSymbol, NodeType, NodeConstructor, NodeService, NodeBinding,
	NodeBundle, NodeConfigKey, NodeRoute, NodeDTO, NodeValidator, NodePermission,
	NodeRepository, NodeMigration, NodeMessage, NodeHandler, NodeEvent,
	NodeSchedule, NodeWorkflow, NodeTemplate, NodeComponent, NodeSlot, NodeAsset,
	NodeTranslationKey, NodeTest, NodeExternalResource NodeKind = ...
)

func ParseNodeKind(s string) (NodeKind, error)
func (k NodeKind) String() string

type EdgeKind string

const (
	EdgeDeclares, EdgeImports, EdgeImplements, EdgeBinds, EdgeInjects,
	EdgeDecorates, EdgeHandles, EdgeAccepts, EdgeReturns, EdgeValidates,
	EdgeAuthorizes, EdgePublishes, EdgeConsumes, EdgePersists, EdgeRenders,
	EdgeIncludes, EdgeReferences, EdgeSchedules, EdgeCovers, EdgeObservedCalls EdgeKind = ...
)

func ParseEdgeKind(s string) (EdgeKind, error)
func (k EdgeKind) String() string

type Confidence uint8

const (
	VerifiedStatic Confidence = iota + 1
	Declared
	ObservedRuntime
	Inferred
	Unknown
)

func ParseConfidence(s string) (Confidence, error)
func (c Confidence) String() string

type Node struct {
	ID   string
	Kind NodeKind
	Name string
}

type Edge struct {
	From       string
	Kind       EdgeKind
	To         string
	Confidence Confidence
	Evidence   string
}

type Graph struct {
	Nodes []Node
	Edges []Edge
}

type ProblemKind uint8

const (
	InvalidNode ProblemKind = iota + 1
	DuplicateNode
	InvalidEdge
	MissingEndpoint
	MissingEvidence
)

func (k ProblemKind) String() string

type Problem struct {
	Kind    ProblemKind
	Subject string
	Detail  string
}

func (p Problem) Error() string

type Problems []Problem

func (p Problems) Error() string

func (g Graph) Validate() Problems

type ValidationError struct {
	Field   string
	Problem string
}

func (e *ValidationError) Error() string
```

The constants are written in the table above for brevity; the source spells each
one with its literal string, so `NodeConfigKey` is `"config key"` and
`EdgeObservedCalls` is `"observed-calls"`.

### 6. Error model

`Problem` implements `error`, `Problems` is the batch. `ValidationError` is the
single-value form returned by a parser, and it names the field. The five problem
kinds cover what a graph can get wrong about itself; a partial analysis that
cannot resolve a package is a different report, owned by the extractor and
delivered with the graph rather than inside it.

### 7. Allowed ecosystem dependencies

`contracts`, plus component analyzers, matching the specification §2 row:

| Component | Allowed direct ecosystem dependencies |
|---|---|
| `intelligence` | `contracts`, component analyzers |

Not published yet, so v0.1.0 has no `require` line. Each analyzer is its own
module, which is what keeps the graph library from depending on every component.

### 8. Descriptor node kinds exported to the intelligence graph

This component defines the vocabulary itself: the twenty-six node kinds and
twenty edge kinds above are the graph contract other components write against.
v0.1.0 emits no graph of its own; it publishes the names and validates one a
producer passed in.

### 9. Milestone and compatibility

v0.1.0 is the vocabulary and validation, in M1. The extractor, queries, the local
index, architecture enforcement and snapshot addressing are later milestones. A
new node or edge kind is an additive change; removing or renaming one is a major
version, because it invalidates every stored graph.

## Non-goals

- **An LLM or an embedding index.** The graph is static analysis plus declared and
  observed data.
- **A runtime dependency for applications.** Nothing in the distribution imports
  this module to serve a request.
- **The query surface.** Overview, impact, route trace and the rest are §12
  queries, added with the index.
- **Snapshot determinism in v0.1.0.** Content addressing needs a producer; the
  vocabulary comes first.

## Consequences

A producer cannot emit a relationship outside the contract, and it cannot emit one
without evidence, so a downstream consumer can treat a `VerifiedStatic` edge as
something a human could check. The cost is that some early analyses will have to
say `Inferred` with weaker evidence instead of a confident guess, which is the
honest rank for them.

## Validation

```console
$ test -s docs/adr/0001-public-contract.md
$ go vet ./...
$ go test -race ./...
$ xdrun ci
```

The probe compiles the sketch; its tests parse every node and edge kind, every
confidence category, and each of the five problem kinds, plus determinism. The
specification's §12 examples are JSON and YAML, not Go, so there is no Go example
to amend.
