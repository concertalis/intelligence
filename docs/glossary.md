# Glossary

## Node

One entity in the graph, carrying a stable qualified ID, a kind and a name.

## Qualified ID

The stable string that names a node across analyses, such as `service:app.UserService`.

## Node kind

One of the twenty-six typed names a node may carry, such as `service`, `route` or `config key`.

## Edge

One directed relationship between two nodes, carrying its kind, a confidence category and the evidence that supports it.

## Edge kind

One of the twenty typed relationship names, such as `declares`, `handles` or `observed-calls`.

## Evidence

The file and line, descriptor, generated fingerprint or recorded observation that justifies an edge.

## Confidence

The category that says how a relationship was established: verified static, declared, observed runtime, inferred or unknown.

## Graph validation

The single pass that rejects duplicate node IDs, unknown kinds, missing edge endpoints and edges without evidence.

## Problem

One named graph failure, carrying a kind, the subject it concerns and a detail sentence.
