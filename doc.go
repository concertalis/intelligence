// Package intelligence describes the semantic graph of a Concertalis codebase:
// the node and edge vocabulary, the confidence a relationship carries and the
// evidence that supports it.
//
// The graph is static first. Every node has a stable qualified ID, a kind and a
// name; every edge names its endpoints, its kind, how sure the analysis is and
// the evidence that supports it. A relationship the analysis cannot establish is
// left out or marked unknown, never invented, so a consumer can tell a verified
// import from a guess.
package intelligence
