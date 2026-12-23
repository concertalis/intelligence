# ADR 0002: Ingestion, queries and architecture rules

- **Status:** Accepted
- **Date:** 2026-12-22
- **Deciders:** Phillarmonic Software
- **Scope:** the v0.3.0 public API of `github.com/concertalis/intelligence`,
  extended by the 2026-12-22 amendments for v0.4.0, v0.5.0 and v0.6.0; the
  v0.6.0 amendment was accepted on 2026-12-23
- **Sources:** [ADR 0001](0001-public-contract.md), the component descriptor
  packages

## Context

ADR 0001 fixed the graph vocabulary, validation, deterministic snapshots and the
Go analyzer. Three facts shape the next layer:

- Every component writes a different descriptor format. Container and console
  write an object with `nodes` and `edges`; config and kernel write an array of
  nodes; http and openapi write an array of nodes with a `source` field;
  validator writes one object; libretto writes an object with `nodes` and
  `edges` but unprefixed IDs and a `1.0.0` schema string.
- The analyzer and the descriptors do not meet. The analyzer emits `package`,
  `symbol` and `type` nodes; descriptors emit routes, services, bundles and
  other application nodes. Without a link between them, an impact question stops
  at the first package.
- The analyzer does not load tests, so there is nothing to select from yet.

## Decision

### 1. Ingestion

The new `ingest` package reads descriptor documents and merges graphs without
importing any component package.

```go
type Component string

const (
	ComponentConfig    Component = "config"
	ComponentConsole   Component = "console"
	ComponentContainer Component = "container"
	ComponentHTTP      Component = "http"
	ComponentKernel    Component = "kernel"
	ComponentLibretto  Component = "libretto"
	ComponentOpenAPI   Component = "openapi"
	ComponentValidator Component = "validator"
)

type Source struct {
	Component Component
	Name      string // shown in errors, for example the file name
	Data      []byte
}

type Result struct {
	Graph  intelligence.Graph
	Errors []error
}

func Load(sources ...Source) (Result, error)
func Merge(graphs ...intelligence.Graph) (Result, error)
```

The caller names the component; ingestion never guesses the format from the
content. An unknown component is an invalid call and `Load` returns an error
without a graph. An empty `Name` is allowed and is rendered as `<unnamed>` in
errors.

Each format is decoded with private structs matching the component's wire shape:

| Component | Shape | Span field | Notes |
|---|---|---|---|
| `container`, `console`, `staffetta` | object with `nodes` and `edges` | `source_span` | closest to the graph; staffetta also carries a `revision` |
| `config`, `kernel` | array of nodes | `source_span` | extra fields; kernel has `requires` |
| `http`, `openapi` | array of nodes | `source` | openapi may have an empty source |
| `validator` | one object | `source` | no `name`; use the part of the ID after the colon |
| `libretto` | object with `nodes` and `edges` | `span` | schema version `1.0.0`, IDs look like `libretto/card` |

Reading rules:

- The document schema version, where the format carries one, and every node's
  schema version must satisfy `intelligence.SchemaVersion().Accepts`. An absent
  or unknown version is an error naming the source.
- Unknown fields are ignored because a minor version may add some.
- A source larger than 64 MiB is refused. Trailing data after the JSON value is
  refused, and so is a `null` document. An unknown node kind, an ID whose prefix does not match its kind, a
  malformed span, an edge with a missing endpoint or a duplicate node are refused.
- A bad source contributes nothing to the result graph and appends one error
  naming the source to `Result.Errors`. Other sources still load. The returned
  error is only for an invalid call.
- Libretto IDs have no kind prefix. Ingestion adds the kind prefix from each
  node's kind: `component:libretto/card`, `slot:libretto/card.body`. Edge
  endpoints are rewritten through the same node map. An edge whose endpoint
  names no node is refused, and so are two nodes with the same original ID,
  even of different kinds, because an edge could mean either.
- A validator node's `name` is the part of its ID after the first colon; a
  validator structure has no separate name field.
- Node fields map to the graph fields directly: `id`, `kind`, `name`,
  `schema_version`, the span field, `module_version` and `revision`. A
  libretto `module` field and every per-node evidence field have no graph slot
  and are dropped.
- `staffetta` writes the graph object with a `revision` field and
  `source_span` on each node. Its `symbol:` publisher nodes may use the full
  `import/path.Func` spelling while the analyzer writes the short name; see
  the staffetta amendment below.

**Confidence is kept from the producer.** Libretto writes `verified static`
because its compiler checked the relationship, and ADR 0001 says a confidence
category is never changed by a consumer. This departs from the simpler idea
that ingested edges are always `declared`; edges created by ingestion itself
are `declared`, or `inferred` where this ADR says so.

**Extra fields.** `Node` has no slot for a default, a constraint, a role or an
opaque flag. They are left out rather than changing the graph schema in this
release:

- config: `default`, `required`, `secret`, `reloadable`.
- kernel: `roles`, `contributions`, `opaque`. `requires` is the one exception:
  each requirement becomes a `references` edge from the requiring bundle to the
  required bundle, `declared`, with evidence `file:line: <bundle> requires
  <required>` using the requiring bundle's span. Contributions do not become
  edges because their IDs are free text and may match no node.
- validator: the whole `constraints` list (paths, rule, message, params,
  groups, schema keywords and runtime-only flag).
- libretto: `module` and the per-node `confidence`.
- every format: the per-node `evidence` string.

**Merge.** `Merge` validates each input graph; an invalid graph contributes
nothing and appends one error to `Result.Errors`. Valid graphs are merged:

- Nodes with the same ID and kind become one node. An empty field (zero
  version, zero span, empty string) takes the other node's value.
- Two different non-empty values are a conflict. One error per conflicting
  field is appended, and the value kept is the fixed winner: for string fields
  the lexicographically smaller value, and for the span and schema version the
  lexicographically smaller canonical tuple `file:start_line:start_column:
  end_line:end_column` and `major.minor.patch`. The result therefore does not
  depend on input order.
- Nodes with the same ID and different kinds cannot merge. One error is appended
  and the node with the lexicographically smaller kind is kept.
- Edges are keyed by `from`, `kind` and `to`, because `Graph.Validate`
  refuses a second edge with the same ends and kind. When several facts share
  that key, the winner is the smallest confidence value (strongest: verified
  static before declared before observed runtime before inferred before
  unknown), then the lexicographically smallest evidence string. This is a
  fixed rule, not an error, so the merged graph is order-independent.
- `dto:User` from openapi and `dto:app.User` from http may be the same type;
  they are not guessed into one node and stay separate.

**Linking.** `Merge` adds an edge only where it can prove or cite something:

1. A `constructor:` and a `symbol:` node with the same text after the colon
   name the same Go function. Add a `references` edge from the constructor to
   the symbol, confidence `declared`, evidence naming the constructor and the
   symbol.
2. A non-package node whose span has a file and start line, and whose file
   directory is the directory of exactly one analyzed package (a package node
   with a non-zero span), gets a `declares` edge from that package node to the
   node, confidence `inferred`, with `file:line` and the node ID as evidence.
   When zero or several analyzed packages share the directory, no edge is
   added. Both sides must use paths relative to the same directory; an absolute
   path on one side and a relative path on the other does not match.
3. `service:*app.UserService` holds a package name, not an import path. It is
   not linked to a type node.

### 2. Tests in the analyzer

`analyze.Request` gains `Tests bool`. When it is false, the output is exactly
the same as before.

When `Tests` is true:

- One `test` node is emitted for each `Test`, `Benchmark`, `Fuzz` and
  `Example` function in a `_test.go` file, with ID
  `test:<package path>.<name>`. An external test package keeps its `_test`
  suffix in the package path, so an internal and an external test cannot
  collide.
- The package under test declares the node with a `declares` edge, including
  for an external test package: `package:example.com/app` declares
  `test:example.com/app_test.TestX`.
- Every test has a `references` edge to every package imported by any
  `_test.go` file of the same test package. The edge is `verified static` and
  its evidence is the import line. It is not limited to the test's own file
  because helpers may live in another `_test.go` file.
- `_test.go` files emit no `imports` edges and no symbol or type nodes.
  Architecture rules describe production code.
- `go/packages` returns a package several times when tests load: plain, with
  its tests, the external test package and the generated test program. Package
  storage is keyed so that a test variant cannot overwrite the production
  package's files, spans or symbols.

### 3. Queries

The new `query` package reads snapshots.

```go
type Coverage struct {
	Complete bool
	Reasons  []string
}

type Options struct {
	Depth    int    // 0 -> DefaultDepth (3); maximum MaxDepth (32)
	PageSize int    // 0 -> DefaultPageSize (100); maximum MaxPageSize (1000)
	Cursor   string // empty starts the first page
}

type Item struct {
	Node     intelligence.Node
	Distance int
	Edge     *intelligence.Edge // edge that led to the node; nil for a root
}

func New(snapshot intelligence.Snapshot, coverage Coverage) (*Index, error)
```

`New` validates the snapshot graph and requires the snapshot hash that
`BuildSnapshot` produces. `Coverage` is copied and every query result repeats
it. `RouteTrace`, `MessageTopology` and `AffectedTests` also mark the coverage of
their own result incomplete and add a reason when the graph lacks the data they
need, so a caller does not have to know which descriptors are thin.

**Bounds and paging.** A negative depth or page size, or one over the maximum,
is an error. Each query also stops after `MaxVisited = 10000` explored nodes.
Results are ordered by distance and then by node ID. BFS visits each node once,
so a cycle always ends. Items with equal distance and ID cannot occur.

Each result has `Coverage`, `NextCursor`, `Truncated`,
`TruncatedByDepth` and `TruncatedBySize`. `TruncatedByDepth` is set when an
edge could lead past the depth bound. `TruncatedBySize` is set when the visit
cap was reached or more items remain for another page; `Truncated` is either.
A non-empty `NextCursor` fetches the next page. A cursor is opaque base64url
text carrying the snapshot hash, the coverage, the query name, its arguments,
depth, page size, page offset and a checksum. Using a cursor with any other
snapshot, coverage, query or arguments is an error, not a wrong page. An
unknown node ID is an error. A result with no items is not an error.

**Methods.**

| Method | Answer |
|---|---|
| `Overview(Options)` | counts of nodes and edges per kind, and the sorted package IDs (counts are complete; packages are paged) |
| `Dependencies(nodeID string, direction Direction, Options)` | following outgoing edges (`Forward`) or incoming edges (`Reverse`), excluding the start node |
| `RouteTrace(routeID string, Options)` | the route and everything reachable from it (see below) |
| `MessageTopology(Options)` | publishers, handlers and consumers per message or event node, paged by message ID |
| `Impact(nodeID string, Options)` | what a change to the node may affect, excluding the start node |
| `AffectedTests(nodeID string, Options)` | candidate or exhaustive tests after a change |

Each item carries a pointer to the edge that discovered it, so the reader sees
the evidence. When two edges can discover a node at the same distance, the
lexicographically smallest edge key (kind, then from, then to, then evidence)
wins.

**RouteTrace.** The traversal is outgoing edges in the usual direction, plus
incoming `declares` edges so a route reaches the package that declares it, and
incoming `handles` and `authorizes` edges of the route itself. The trace stops at
a package: following its contents or imports would bring in other routes and
their handlers. A non-route node is an error. The route itself is the distance-0
item with no edge. The `http` v0.3.0 graph exports route, handler, DTO and
permission nodes with declared `handles`, `accepts`, `returns` and
`authorizes` edges, so a trace reaches the handler, its analyzed symbol and
package, the DTOs and the permissions. A route with no `handles` edge adds a
coverage reason saying its handler is unknown; a route with neither a
`handles` nor an `authorizes` edge also adds the missing security reason. A
route with a `handles` edge and no `authorizes` edge declares no permission,
which is known.

**MessageTopology.** A message/event node's publishers, handlers and consumers
are the other endpoints of connected `publishes`, `handles` and `consumes`
edges (in either direction), each with its edge, sorted by node ID. A graph
with no message or event nodes returns an empty result, not an error, and adds a
coverage reason naming the missing messages.

**Impact.** Every node follows incoming edges (things that reference, inject,
bind, return, validate, handle, authorize, declare or import it). In addition:

| Changed node | Extra direction |
|---|---|
| `binding` | outgoing `binds` edge to the service it binds |
| `constructor` | outgoing `returns` edge to the service it returns |
| `package` (only when it is the start node) | outgoing `declares` edges to the package's contents |
| `symbol` | incoming `declares` reaches its package; incoming `imports` then reaches packages importing it; `declares` is not followed forward from those reached packages |

Impact stops at a `test` node. A test that references a changed package is
affected, but the package that declares the test is not.

The analyzer does not record which function calls which, so a symbol's impact
travels through its package and its importers rather than pretending to know
call sites.

**AffectedTests.** A path runs from the changed node through the Impact rules
to an affected package, then one edge to a test: `declares` from an affected
package to its test, or the reverse of a `references` edge from a test to an
affected package. The depth bound covers the whole path. The result carries
the tests ordered by distance and ID and states `Selection`: `candidate`
unless `Coverage.Complete` is true and the full selection across all pages
contains every `test` node in the graph, in which case it is `exhaustive`. A
graph with no `test` nodes is never `exhaustive` and adds a coverage reason. A
changed test selects itself at distance 0 with no edge.
Static imports cannot rule out a test that starts a program or reads a file,
so callers treat the selection as candidates unless it is exhaustive.
A changed package includes its own tests.

### 4. Architecture rules

The new `rules` package loads a YAML architecture document and checks a
snapshot. `go.yaml.in/yaml/v3` becomes a dependency of the module, imported
only by `rules`.

```go
type Config struct { /* architecture: layers, exempt, rules, suppressions */ }

func Parse(data []byte) (Config, error)
func LoadFile(path string) (Config, error)
func Check(snapshot intelligence.Snapshot, config Config, coverage query.Coverage) (Report, error)

type Status string // "pass", "violation", "unknown"
type Severity string // "error", "warning"

type Finding struct {
	Rule        string
	Severity    Severity
	Message     string
	Evidence    []string
	Package     string
	Suppression *Suppression
}

type RuleResult struct {
	Rule     string
	Status   Status
	Reason   string
	Findings []Finding
}

type Report struct {
	Rules    []RuleResult
	Warnings []Finding
}

func (r Report) ShouldFail() bool
```

**Loading.** The document is limited to 1 MiB. Unknown fields, unknown layers
named in `may_depend_on`, unknown rule names, a package pattern that matches
two layers, and an exemption or suppression without a reason are refused with
an error. A layer may always depend on itself. A package pattern is an exact
package path, or a path ending in `/...` which matches that package and every
package below it. Rules not enabled in `rules` are omitted from
`Report.Rules`.

**Exemptions and suppressions.** An exempt package is removed from the layer
checks; it is not required to belong to a layer. A suppression matches a
finding when the rule IDs and package names match. Suppressed findings stay in
`Report.Rules` with `Suppression` set, and do not make `ShouldFail` true. A
suppression that matches no finding becomes a warning in `Report.Warnings`.
For a circular-dependency finding the package field is the lexicographically
first node ID in the cycle, and for a message-handler finding it is the message
or event node ID.

**Rule results and coverage.** An enabled rule reports `pass`, `violation` or
`unknown`. A violation finding has severity `error`. Every `unknown` has a
non-empty reason saying what is missing. With incomplete coverage a rule may
report a violation it found, but never `pass`: with no violation it reports
`unknown` and repeats why coverage is incomplete. A violation also carries a
reason when part of the rule could not be checked, so suppressing the finding
does not hide the gap. A rule with nothing to check is `unknown`, not `pass`. An
analyzed package is a package node with a non-zero span. A package that was only
imported needs no layer and its own imports are unknown, but an import of it from
an analyzed package is still checked when a layer matches it. An analyzed package that belongs to no layer and is not
exempt makes `layer-dependency` `unknown`, not `pass`.

| Rule ID | Check |
|---|---|
| `layer-dependency` | Follow `imports` edges between packages in layers. A violation is an import from a package in layer A to one in layer B when A may not depend on B and A and B are different layers. Evidence is the import edge's file and line. With no analyzed, non-exempt package the rule is `unknown`. |
| `circular-dependency` | Find a cycle through `injects` and `binds` edges, and a cycle through bundle-to-bundle `references` edges (which is how kernel `requires` is ingested). A `binds` edge from a binding is followed backwards, because a service depends on its binding. The findings together cover every edge that lies on a cycle rather than listing every distinct cycle, which could take exponential time. Evidence is the cycle's edge evidence. With no service, binding, constructor or bundle node the rule is `unknown`. Go already refuses import cycles. |
| `global-service` | Always `unknown`: the graph does not separate package variables from constants. |
| `constructor-injection` | Always `unknown`: the graph does not record how services are constructed. |
| `message-handler` | A message or event node with no connected `handles` edge is a violation. When there are no message or event nodes the rule is `unknown` (there is no message descriptor yet). |
| `route-security` | A route with an `authorizes` edge is fine. A route with a `handles` edge and no `authorizes` edge is a violation, with the route ID in `Package` and the route's file and line as evidence. A route with neither edge is `unknown` with a reason naming an older `http` export or an anonymous handler (`HandlerSymbol` solves the second). With no routes the rule is `unknown`. A violation and an unknown route together give `violation` with the unknown routes in `Reason`. A public route is suppressed with a reason. A pass means every route declares a permission, not that anything enforces it. |

`ShouldFail` reports true when a rule is `violation` and has at least one
finding with no suppression. Suppressed violations and `unknown` rules do not
make it true, but both stay visible in the report.

### 5. Out of scope

This release adds no command-line tool, stored index, server or incremental
analysis, and does not change any component descriptor. Missing descriptor
fields that make a query weaker are listed in the review results.

## Consequences

- Descriptors from every current component can be loaded into one graph and
  merged with `analyze.Analyze`.
- A merged graph is deterministic and keeps evidence for every edge.
- Queries are bounded, pageable and bound cursors to one snapshot and one query
  call, so a cursor cannot silently answer a different question.
- Architecture rules can distinguish pass, violation and unknown, so an
  incomplete graph is visible instead of falsely green.
- Libretto's verified-static edges keep their confidence. Global services and
  constructor injection remain explicitly incomplete until their producers
  export more; `http` routes carry handler, DTO and permission nodes with
  their declared edges, and `staffetta` messages and events carry declared
  handler, DTO, publisher and consumer edges; worker `consumes` edges arrived
  in v0.6.0.

## Amendments

### 2026-12-22 — http route graph and route security (Accepted)

This amendment builds on the v0.3.0 contract above
and changes no other component.

- **Ingestion of both http shapes.** `ingest.ComponentHTTP` accepts the
  `http` v0.3.0 object (`schema_version`, `nodes`, `edges`) as well as the
  v0.2.0 array of nodes. The caller still names the component; only the first
  non-whitespace JSON token chooses the shape (`{` or `[`). Both shapes get
  the same checks: document and node schema versions, kinds, ID prefixes,
  spans, missing edge endpoints, duplicate nodes, `null`, trailing data and
  the 64 MiB size limit. The v0.2.0 array still loads unchanged.
- **Handlers link to code.** In `Merge`, a `handler:` node and a `symbol:`
  node with the same text after the colon are the same function. `Merge` adds
  a `references` edge from the handler to the symbol, confidence `declared`,
  evidence naming both nodes, as it already does for constructors. The `http`
  producer writes a route's `handles` edge and its `authorizes` edges
  together; `intelligence` relies on that.
- **`route-security` answers.** A route with an `authorizes` edge is fine. A
  route with a `handles` edge and no `authorizes` edge is a violation: the
  route declares no permission. A route with neither edge is `unknown` because
  the data may be missing; its reason names the two possibilities, an older
  `http` export without edges or an anonymous handler, and says
  `HandlerSymbol` solves the second. The rule is `unknown` with no routes and
  passes only when every route is fine and coverage is complete. A violation and
  an unknown route can appear together; the status is then `violation` and
  `Reason` names the routes that could not be checked. A violation finding has
  the route ID in `Package` so it can be suppressed, and the route's file and
  line as evidence. A public route is a suppression with a reason, which stays
  in the report as a written record. A pass means every route declares a
  permission; it does not prove that anything enforces it.
- **`RouteTrace` follows the same logic.** With a `handles` edge and no
  `authorizes` edge, the route has no declared permission and that is known,
  so the trace does not report missing security data. With neither edge, it
  keeps the two missing-data reasons it gives today; with only one missing edge,
  the corresponding reason remains.


### 2026-12-22 — staffetta message descriptors

This amendment builds on the v0.4.0 contract above and changes no other
component.

- **Ingestion of the staffetta export.** `ingest.ComponentStaffetta` reads the
  `staffetta` descriptor graph object with `schema_version`, `revision`,
  `nodes` and `edges`, using the same graph-document loader and checks as
  `container` and `console`: document and node schema versions, node kinds,
  ID prefixes, spans, missing edge endpoints, duplicate nodes, `null`, trailing
  data and the 64 MiB size limit. A bad source still contributes nothing and
  records one error.
- **Message vocabulary.** The document emits `message`, `event`,
  `handler`, `DTO` and `symbol` nodes and declared `handles`, `accepts`,
  `returns`, `publishes` and, since the v0.6.0 amendment below, `consumes`
  edges. Message versions are not part of node IDs;
  they appear in edge evidence such as `internal/users/bus.go:12 registers
  users.create v1`. Only message and event nodes carry a source span, and only
  when the producer recorded an origin. Anonymous handlers still get a
  `handler:anonymous/<message>/<number>` node; shared types, handlers and
  publishers are one node each and repeated edges collapse to one.
- **Symbol spellings merge.** A `symbol:` node from the `staffetta` export
  carries the full `import/path.Func` spelling while the analyzer writes the
  short `Func` or `Receiver.Method` name for the same ID. `Merge` treats the
  full subject and a dot-separated suffix of it as the same symbol, keeps the
  shortest spelling and records no conflict; an unrelated name is still a
  conflict. Without this, merging a staffetta publisher with analyzed code
  would report a name conflict for one node.
- **No query or rule change.** `Merge` already adds a declared `references`
  edge from a `handler:` node to the matching `symbol:` node, so an analyzed
  handler reaches its message and that message's publishers through `Impact`.
  A publisher is a `symbol:` node and shares its ID with the analyzed symbol.
  A `dto:` type shared with an `http` route reaches both the route and the
  message. `MessageTopology` lists publishers, handlers and consumers from the
  declared edges; consumers come from worker `consumes` edges as recorded in
  the v0.6.0 amendment below. `message-handler` passes when every message and
  event node has a connected `handles` edge and coverage is complete, reports a
  declared message with no handler, and also reports an event with no
  subscriber; an intentional one is recorded as a suppression with a reason.
- **Worker consumer edges.** The v0.6.0 amendment below adds declared
  `consumes` edges from workers; the loader, queries and rules did not change.

### 2026-12-22 — staffetta worker consumers (accepted 2026-12-23)

This amendment extends the accepted staffetta amendment above for v0.6.0 and
changes no loader, query or rule code.

- **Worker consumer edges.** The staffetta descriptor now emits a declared
  `consumes` edge from each handler of a message on a worker's queue to that
  message or event, with evidence such as `worker mail reads queue emails for
  users.create v1`. The existing `handles` edge remains. There is no worker or
  queue node; worker and queue names live in the evidence. A message with a
  queue but no worker still has no `consumes` edge.
- **Topology consumers.** `MessageTopology` lists consumers from connected
  `consumes` edges in either direction, each with its discovering edge and
  evidence, just as it lists publishers and handlers. A graph without
  `consumes` edges, including a v0.5.0 document, still loads and simply has
  no consumers.
- **Impact.** Because the edge goes from the consuming handler to the message
  or event, `Impact` of a message or of its type reaches the consuming
  handlers through incoming `consumes` edges.
- **message-handler stays on handles.** Only a connected `handles` edge
  satisfies `message-handler`; a `consumes` edge alone does not count as a
  handler. The rule and query code are unchanged.
- **Golden fixture and compatibility.** The copied staffetta golden fixture
  gains a queued command, a queued event with two subscribers, a worker and
  their `consumes` edges. The previous v0.5.0 fixture is kept as a legacy test
  and still loads with its 11 nodes and 12 edges.
