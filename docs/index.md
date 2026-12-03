# A semantic graph format for Go codebases

Intelligence is a Go library for teams that need one graph format for a
codebase, shared by every analyzer that produces it and every tool that reads
it. It fixes the node and edge vocabulary, requires evidence on every edge, and
validates a graph before a consumer sees it.

> **Status: v0.1.0, contract only.** The v0.1.0 surface is fixed by the
> [public contract ADR](adr/0001-public-contract.md) and compiled in
> `internal/probe`; no implementation ships with the release yet.

## What it does

- **A fixed vocabulary.** The node and edge kinds from the specification, so two
  analyses of the same codebase produce graphs that mean the same thing.
- **Evidence on every edge.** An edge without evidence is a bug, not a shortcut.
- **Confidence as a category.** Verified static, declared, observed runtime,
  inferred or unknown — kept apart so a runtime observation never reads as a
  static proof.
- **Validation before publication.** A graph with a duplicate node, an edge to a
  missing node or an unknown kind is rejected before a consumer sees it.

The graph is not an LLM, an embedding index or a runtime dependency. It is Go AST
and type information plus generated descriptors and explicit annotations.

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

## Module

```text
github.com/concertalis/intelligence
```

Ecosystem dependency: `contracts`, plus component analyzers. Not published yet, so
v0.1.0 has no `require` line and the probe keeps its shapes locally.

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
