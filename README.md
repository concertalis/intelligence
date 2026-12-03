# Intelligence

**Documentation:** <https://concertalis.github.io/intelligence/> — guides, the public contract ADR and the API reference.

Semantic graph and application analysis engine: static facts, descriptor ingestion, queries and architecture rules.

> **Status: v0.1.0, contract only.** v0.1.0 publishes the public contract in
> [ADR 0001](docs/adr/0001-public-contract.md); no implementation ships yet, so
> the importable package carries only its package documentation. The proposed
> surface comes from the
> [ecosystem specification](https://github.com/concertalis/documentation/blob/master/spec/concertalis-ecosystem-spec.md) (§12).

## Module

```text
github.com/concertalis/intelligence
```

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
