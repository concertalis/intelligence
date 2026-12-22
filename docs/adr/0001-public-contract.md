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

## Amendments

### 2026-12-22 — Implementation additions for M1

The work after the v0.1.0 contract sketch added types, methods and one
subpackage to the public surface. Everything below is additive: no node kind,
edge kind, confidence category, problem kind or previously documented identifier
was removed or renamed.

**Schema introspection.** `SchemaVersion()` reports the graph schema version as
`contracts.SchemaVersion` (`Major: 1`), and `NodeKind.IDPrefix()` returns the
lower-cased kind literal with spaces replaced by hyphens, as section 1
describes. `Schema()` returns a `SchemaDocument` listing the schema version,
every node kind with its derived ID prefix, the edge kinds, the confidence names
and the problem kind names. The document has no maps and its slices are in fixed
order, so its JSON is byte-stable; `testdata/schema.golden.json` fixes the
output.

**Confidence JSON.** `Confidence` now marshals as the lower-case name
`String()` returns and unmarshals through `ParseConfidence`. An unknown
confidence is a `ValidationError`, so a stored graph cannot silently read an
unrecognised category.

**Snapshots.** `BuildSnapshot` takes a `Graph` and `SnapshotMetadata` and returns
a `Snapshot` with `Metadata`, a redacted canonical `Graph` and a content hash.
Metadata records the schema version, `GOOS`, `GOARCH`, sorted unique build tags,
and optional workspace replacements and generated files; an empty schema version
defaults to `SchemaVersion()` and an empty target defaults to the current
runtime. Redaction runs before validation. Nodes are ordered by ID, kind and
name, edges by from, kind, to, confidence and evidence, and the SHA-256 hash is
computed over the JSON encoding of the canonical metadata and graph with a
`sha256:` prefix. The input graph is never modified. This supersedes the
non-goal in the original v0.1.0 sketch and provides snapshot addressing ahead of
the query index.

**Redaction.** `RedactionMarker` is `"[REDACTED]"`. Snapshot redaction rewrites
PEM private keys, `Bearer` and `Basic` credentials, URI userinfo credentials,
password-, token- and key-like assignments, AWS access keys, GitHub tokens and
`sk-` API tokens in node IDs, names, module versions, revisions, source span
files and edge endpoints and evidence. It is deterministic and idempotent: an
already redacted value keeps its marker and does not gain a second bracket or
double-apply. Secret-like keys may carry leading underscores, underscore-,
hyphen-, space- or dot-separated prefixes, or a camelCase suffix, so
`_password`, `__token`, `db_password`, `DB_PASSWORD`, `db.password`,
`dbPassword`, `accessToken`, `dbPassword: hunter2` and
`db_password: hunter2` are recognised, while `compassword=x`, `COMPASSWORD=x`
and `tokenizer=x` are not. Compound keywords are listed whole, including
`secret_key`, `secret-key`, `secretKey` and the spaced forms `secret key`,
`api key`, `access key` and `private key`, so `"db password":"hunter2"`,
`"Secret Key":"hunter2"`, `"api key":"hunter2"`, `"access key":"hunter2"`,
`"private key":"hunter2"`, `secret_key=hunter2` and `secretKey=hunter2` are
redacted. A keyword may also follow a capital letter or a digit when the
keyword starts with a capital and contains a lower-case letter, so
`DBPassword`, `AWSSecret`, `AWSAPIKey` and `db2Password` are recognised,
`COMPASSWORD` is not, and `OAuth` is excluded by name. An `=` after a
secret-like key is always an assignment, even after a slash, so
`secrets/password=hunter2`, `a/db-password=hunter2`, `db.password=hunter2` and
`https://h/x?token=hunter2` are redacted. A `:` followed by whitespace is always
an assignment, even inside a path, so `secrets/password: hunter2` and
`a/db-password: hunter2` are redacted. A `:` with no whitespace after it is not
an assignment when the key sits inside a path segment: the text after the
preceding `/` up to the key contains no whitespace, quote, `/`, `?`, `#`, `&`,
`=`, `,`, `;` or `:`. That preserves `route:/token:refresh`,
`route:POST /token:refresh`, `route:POST /token:revoke`,
`route:POST /access_token:refresh`, `route:POST /my-token:refresh`,
`route:POST /my-token:revoke`, `route:POST /refresh-token:rotate`,
`route:POST /v1/user-api-key:rotate`, `route:POST /v1.token:refresh`,
`/token:refresh`, `/access_token:refresh` and `/{token}:refresh` instead of
merging distinct routes into duplicate node IDs, while `token:abc123` is still
redacted. A quoted key closed by a `"`, `'` or backtick before `:` or `=` is an
assignment with or without whitespace, with the camelCase rule applied, so
`"secrets/password":"hunter2"`, `{"dbPassword":"hunter2"}`,
`'token': 'hunter2'`, `"password" = "hunter2"`, `` `password`: hunter2 ``,
`` `password`=`hunter2` `` and `"it's password": "hunter2"` are redacted. A quote
may be preceded by backslashes (escaped JSON): the closing quote of a key must
match the opening quote character and backslash count, so
`{\"password\":\"hunter2\"}`, `{\"dbPassword\": \"hunter2\"}` and the
double-escaped `{\\\"password\\\":\\\"hunter2\\\"}` are redacted. A quoted key
whose text starts with `/` is a route used as a map key and stays intact, as
`{"/token":"POST"}`, `{\"/token\":\"POST\"}` and `` `/token`: POST `` are
preserved. A quoted value ends at the first matching quote that is not itself
escaped (the closing quote matches the opening quote character and backslash
count), so an escaped quote inside `"password":"hun\"ter2"` or
`password="hun\"ter2"` does not end the value; if there is no closing quote the
value is redacted to the end of the string. A camelCase key counts only at a
lower-to-upper boundary (`dbPassword`) or after a capital letter or digit as
described above, and only before `=`, a quoted key, or `:` plus whitespace, so
node IDs containing Go type names such as `field:pkg.DBPassword:json` are not
changed. The route-path rule was added after review: the earlier word-boundary
match redacted `route:/token:refresh` and `route:/token:revoke` to the same ID,
producing duplicate nodes and failing `BuildSnapshot` validation; the second
pass added slash-`=` and prefixed keys, the third replaced the assignment regex
with a code check for path segments, leading underscores and camelCase, the
fourth added quoted keys and capital- or digit-prefixed keywords, and the fifth
added backslash-escaped and backtick quotes, spaces and compound keywords in
quoted keys, escaped and unterminated quoted values, and replaced the value
regex with a small scanner. The existing golden snapshot output is unchanged.

**Node metadata.** Per section 4, the schema version, source span, module
version and revision arrive with the extractor rather than as empty fields in
v0.1.0. `Node` now carries `SchemaVersion contracts.SchemaVersion`,
`SourceSpan contracts.SourceSpan`, `ModuleVersion string` and
`Revision contracts.Revision`, each tagged with `omitzero` so the v0.1.0 wire
shape stays unchanged when they are unset. A zero span or empty version still
means unknown; these fields are populated as an extractor learns them.

**The `analyze` subpackage.** `github.com/concertalis/intelligence/analyze`
loads Go packages with `golang.org/x/tools/go/packages` and reads declarations
through `go/types`. `Analyze(Request) (Result, error)` accepts a module
directory, package patterns and build tags and returns a graph plus any
per-package errors. It emits package, symbol and type nodes with
`SchemaVersion`, source spans relative to the request directory and module
versions where a module is known, along with `declares` and `imports` edges
marked `VerifiedStatic` with file-and-line evidence. A package that cannot be
loaded or type-checked is reported as a `*PackageError` in `Result.Errors`
while the packages that did load still produce a graph; `Result.Complete()`
reports whether the list is empty. The returned error is reserved for an invalid
request, a failed package load or a graph that does not validate. By approved
decision, a resolved import outside the requested pattern may keep a zero source
span rather than loading more syntax; section 4 already defines a zero span as
unknown, so this is explicit partial analysis rather than a fabricated location.

**Container fixture cross-check.** `testdata/container-two-bindings.golden.json`
is a copy of the container component's descriptor golden fixture. A test parses
it with the versioned schema and checks its schema version, that every node ID
uses the prefix derived from its kind, and that every kind, edge kind and
confidence is accepted and the graph validates.

**Dependencies.** `go.mod` now requires `github.com/concertalis/contracts` and
`golang.org/x/tools` (with `golang.org/x/mod` and `golang.org/x/sync` indirect).
`contracts` is the allowed ecosystem dependency from section 7; `golang.org/x/tools`
is the Go standard tooling library `go/packages` needs, not an ecosystem
component adapter. No `replace` directives are used.

**Route and permission names in redaction (v0.4.0).** In the ID and name of a
`route:` or `permission:` node, and in edge endpoints naming one, an unquoted `:`
with no whitespace after it is not an assignment. Developers write these names
and often use a noun:verb form, so `permission:password:reset` and
`permission:password:change` were redacted to the same ID and `BuildSnapshot`
failed. The cost is that a secret written as `password:hunter2` in such a name is
no longer removed by the assignment rule. `=`, `:` plus whitespace, quoted keys
and the credential patterns still apply there, and every other field, including
edge evidence, is unchanged.
