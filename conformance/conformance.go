// Package conformance holds reusable checks an extractor runs to prove the
// graph it produces still holds the intelligence contract. An extractor passes
// its own testing handle, so this package imports no test framework and depends
// only on the intelligence root package.
//
// Call All with the extractor's graph, or call Validate, IDPrefixes, Snapshots
// and Redaction separately to report each property on its own:
//
//	func TestGraphConformance(t *testing.T) {
//		conformance.All(t, extractor.Graph())
//	}
package conformance

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/concertalis/intelligence"
)

// Reporter is the part of testing.TB the checks use. *testing.T satisfies it.
type Reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

//nolint:gosec // the fixture value is a test constant, not a credential
const fixtureSecret = "conformance-secret-value"

// FixtureGraph returns a valid graph with three nodes and two edges, including
// a kind whose ID prefix contains a hyphen.
func FixtureGraph() intelligence.Graph {
	return intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "config-key:app.port", Kind: intelligence.NodeConfigKey, Name: "app.port"},
			{ID: "package:example.com/fixture", Kind: intelligence.NodePackage, Name: "fixture"},
			{ID: "service:example.com/fixture.Service", Kind: intelligence.NodeService, Name: "Service"},
		},
		Edges: []intelligence.Edge{
			{
				From:       "package:example.com/fixture",
				Kind:       intelligence.EdgeDeclares,
				To:         "service:example.com/fixture.Service",
				Confidence: intelligence.VerifiedStatic,
				Evidence:   "fixture/service.go:3 declares service Service",
			},
			{
				From:       "service:example.com/fixture.Service",
				Kind:       intelligence.EdgeReferences,
				To:         "config-key:app.port",
				Confidence: intelligence.Declared,
				Evidence:   "fixture/service.go:10 reads app.port",
			},
		},
	}
}

// FixtureMetadata returns snapshot metadata with a fixed target so snapshot
// hashes and conformance output are the same on every platform.
func FixtureMetadata() intelligence.SnapshotMetadata {
	return intelligence.SnapshotMetadata{
		SchemaVersion: intelligence.SchemaVersion(),
		GOOS:          "linux",
		GOARCH:        "amd64",
		BuildTags:     []string{"conformance"},
	}
}

// Report collects failures in a slice for a caller that has no testing handle.
type Report struct {
	Failures []string
}

// Helper satisfies Reporter.
func (*Report) Helper() {}

// Errorf satisfies Reporter.
func (r *Report) Errorf(format string, args ...any) {
	r.Failures = append(r.Failures, fmt.Sprintf(format, args...))
}

// Err reports whether any check failed.
func (r *Report) Err() error {
	if len(r.Failures) == 0 {
		return nil
	}
	return errors.New("conformance: " + strings.Join(r.Failures, "; "))
}

// All runs every check against g using FixtureMetadata.
func All(r Reporter, g intelligence.Graph) {
	r.Helper()
	Validate(r, g)
	IDPrefixes(r, g)
	Snapshots(r, g)
	Redaction(r, g)
}

// Validate checks that g validates.
func Validate(r Reporter, g intelligence.Graph) {
	r.Helper()
	if problems := g.Validate(); problems != nil {
		r.Errorf("Validate: graph does not validate: %v", problems)
	}
}

// IDPrefixes checks that every node ID starts with the ID prefix of its kind
// followed by a colon.
func IDPrefixes(r Reporter, g intelligence.Graph) {
	r.Helper()
	for _, node := range g.Nodes {
		prefix := node.Kind.IDPrefix()
		if prefix == "" {
			r.Errorf("IDPrefixes: node %q has no kind prefix", node.ID)
			continue
		}
		want := prefix + ":"
		if !strings.HasPrefix(node.ID, want) {
			r.Errorf("IDPrefixes: node %q of kind %q does not start with %q", node.ID, node.Kind, want)
		}
	}
}

type snapshotBuilder func(intelligence.Graph, intelligence.SnapshotMetadata) (intelligence.Snapshot, error)

// Snapshots checks that g hashes the same across a repeated snapshot and after
// its nodes and edges are reversed and rotated, using FixtureMetadata.
func Snapshots(r Reporter, g intelligence.Graph) {
	r.Helper()
	snapshots(r, g, intelligence.BuildSnapshot)
}

func snapshots(r Reporter, g intelligence.Graph, build snapshotBuilder) {
	r.Helper()
	base, err := build(g, FixtureMetadata())
	if err != nil {
		r.Errorf("Snapshots: BuildSnapshot: %v", err)
		return
	}
	repeat, err := build(g, FixtureMetadata())
	if err != nil {
		r.Errorf("Snapshots: second BuildSnapshot: %v", err)
		return
	}
	if repeat.Hash != base.Hash {
		r.Errorf("Snapshots: second snapshot hash = %s, want %s", repeat.Hash, base.Hash)
	}
	variants := []struct {
		name  string
		graph intelligence.Graph
	}{
		{name: "reversed", graph: reversedGraph(g)},
		{name: "rotated", graph: rotatedGraph(g)},
	}
	for _, variant := range variants {
		snapshot, err := build(variant.graph, FixtureMetadata())
		if err != nil {
			r.Errorf("Snapshots: %s BuildSnapshot: %v", variant.name, err)
			continue
		}
		if snapshot.Hash != base.Hash {
			r.Errorf("Snapshots: %s snapshot hash = %s, want %s", variant.name, snapshot.Hash, base.Hash)
		}
	}
}

// Redaction checks that a secret injected into a node name and into an edge
// evidence is not in the snapshot and leaves the redaction marker behind. A
// graph with no nodes skips the node check, and a graph with no edges skips the
// edge check.
func Redaction(r Reporter, g intelligence.Graph) {
	r.Helper()
	redaction(r, g, intelligence.BuildSnapshot)
}

func redaction(r Reporter, g intelligence.Graph, build snapshotBuilder) {
	r.Helper()
	if len(g.Nodes) > 0 {
		injected := cloneGraph(g)
		injected.Nodes[0].Name = withAssignment(injected.Nodes[0].Name, "password="+fixtureSecret)
		snapshot, err := build(injected, FixtureMetadata())
		if err != nil {
			r.Errorf("Redaction: node name: BuildSnapshot: %v", err)
		} else {
			checkSnapshotSecret(r, "Redaction: node name", snapshot)
		}
	}
	if len(g.Edges) > 0 {
		injected := cloneGraph(g)
		injected.Edges[0].Evidence = withAssignment(injected.Edges[0].Evidence, "token="+fixtureSecret)
		snapshot, err := build(injected, FixtureMetadata())
		if err != nil {
			r.Errorf("Redaction: edge evidence: BuildSnapshot: %v", err)
		} else {
			checkSnapshotSecret(r, "Redaction: edge evidence", snapshot)
		}
	}
}

func checkSnapshotSecret(r Reporter, label string, snapshot intelligence.Snapshot) {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		r.Errorf("%s: marshal snapshot: %v", label, err)
		return
	}
	text := string(encoded)
	if strings.Contains(text, fixtureSecret) {
		r.Errorf("%s: snapshot contains the injected secret", label)
	}
	if !strings.Contains(text, intelligence.RedactionMarker) {
		r.Errorf("%s: snapshot does not contain the redaction marker", label)
	}
}

func withAssignment(value, assignment string) string {
	if strings.TrimSpace(value) == "" {
		return assignment
	}
	return value + " " + assignment
}

func cloneGraph(g intelligence.Graph) intelligence.Graph {
	return intelligence.Graph{
		Nodes: slices.Clone(g.Nodes),
		Edges: slices.Clone(g.Edges),
	}
}

func reversedGraph(g intelligence.Graph) intelligence.Graph {
	reversed := cloneGraph(g)
	slices.Reverse(reversed.Nodes)
	slices.Reverse(reversed.Edges)
	return reversed
}

func rotatedGraph(g intelligence.Graph) intelligence.Graph {
	rotated := cloneGraph(g)
	rotateSlice(rotated.Nodes)
	rotateSlice(rotated.Edges)
	return rotated
}

func rotateSlice[T any](values []T) {
	if len(values) < 2 {
		return
	}
	first := values[0]
	copy(values, values[1:])
	values[len(values)-1] = first
}

// FrameworkFree reports an error when dir/go.mod requires or replaces the
// framework distribution or any of its subpackages.
func FrameworkFree(dir string) error {
	path := filepath.Join(dir, "go.mod")
	// #nosec G304 -- path is <dir>/go.mod for a module the caller named.
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		for field := range strings.FieldsSeq(line) {
			if field == "github.com/concertalis/concertalis" || strings.HasPrefix(field, "github.com/concertalis/concertalis/") {
				return fmt.Errorf("%s names the framework distribution %s", path, field)
			}
		}
	}
	return nil
}
