package conformance_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/conformance"
)

func TestAllFixture(t *testing.T) {
	report := &conformance.Report{}
	conformance.All(report, conformance.FixtureGraph())
	if err := report.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestFixtureGraph(t *testing.T) {
	graph := conformance.FixtureGraph()
	if problems := graph.Validate(); problems != nil {
		t.Fatalf("fixture does not validate: %v", problems)
	}
	if len(graph.Nodes) == 0 || len(graph.Edges) == 0 {
		t.Fatalf("fixture has %d nodes and %d edges, want at least one of each", len(graph.Nodes), len(graph.Edges))
	}
	for _, node := range graph.Nodes {
		want := node.Kind.IDPrefix() + ":"
		if !strings.HasPrefix(node.ID, want) {
			t.Errorf("fixture node %q does not start with %q", node.ID, want)
		}
	}
	meta := conformance.FixtureMetadata()
	if meta.GOOS == "" || meta.GOARCH == "" {
		t.Fatalf("fixture metadata target = %q/%q, want fixed GOOS and GOARCH", meta.GOOS, meta.GOARCH)
	}
	first, err := intelligence.BuildSnapshot(graph, meta)
	if err != nil {
		t.Fatalf("BuildSnapshot fixture: %v", err)
	}
	if !strings.HasPrefix(first.Hash, "sha256:") {
		t.Errorf("fixture snapshot hash = %q, want sha256 prefix", first.Hash)
	}
}

func TestChecksPassFixture(t *testing.T) {
	checks := []struct {
		check func(conformance.Reporter, intelligence.Graph)
		name  string
	}{
		{check: conformance.Validate, name: "Validate"},
		{check: conformance.IDPrefixes, name: "IDPrefixes"},
		{check: conformance.Snapshots, name: "Snapshots"},
		{check: conformance.Redaction, name: "Redaction"},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			report := &conformance.Report{}
			check.check(report, conformance.FixtureGraph())
			if err := report.Err(); err != nil {
				t.Fatalf("%s rejected the fixture graph: %v", check.name, err)
			}
		})
	}
}

func TestValidateFailsInvalidGraph(t *testing.T) {
	bad := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "service:app.Service", Kind: intelligence.NodeService, Name: "Service"}},
		Edges: []intelligence.Edge{{
			From: "service:app.Service", Kind: intelligence.EdgeReferences,
			To: "service:missing", Confidence: intelligence.Declared, Evidence: "app/service.go:1",
		}},
	}
	report := &conformance.Report{}
	conformance.Validate(report, bad)
	err := report.Err()
	if err == nil {
		t.Fatal("Validate accepted a graph with a missing edge endpoint")
	}
	if !strings.Contains(err.Error(), "Validate") || !strings.Contains(err.Error(), "missing endpoint") {
		t.Fatalf("Validate failure = %q, want missing endpoint detail", err)
	}
}

func TestIDPrefixesFailsWrongPrefix(t *testing.T) {
	bad := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "svc:app.Service", Kind: intelligence.NodeService, Name: "Service"}},
	}
	if problems := bad.Validate(); problems != nil {
		t.Fatalf("bad prefix graph should still validate, got: %v", problems)
	}
	report := &conformance.Report{}
	conformance.IDPrefixes(report, bad)
	err := report.Err()
	if err == nil {
		t.Fatal("IDPrefixes accepted a node ID with the wrong prefix")
	}
	if !strings.Contains(err.Error(), "IDPrefixes") || !strings.Contains(err.Error(), "service:") {
		t.Fatalf("IDPrefixes failure = %q, want the expected service prefix", err)
	}
}

func TestSnapshotsFailsInvalidGraph(t *testing.T) {
	bad := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "service:app.Service", Kind: intelligence.NodeService, Name: "Service"}},
		Edges: []intelligence.Edge{{
			From: "service:app.Service", Kind: intelligence.EdgeReferences,
			To: "service:missing", Confidence: intelligence.Declared, Evidence: "app/service.go:1",
		}},
	}
	report := &conformance.Report{}
	conformance.Snapshots(report, bad)
	err := report.Err()
	if err == nil {
		t.Fatal("Snapshots accepted a graph that cannot be snapshotted")
	}
	if !strings.Contains(err.Error(), "Snapshots") {
		t.Fatalf("Snapshots failure = %q, want Snapshots prefix", err)
	}
}

func TestRedactionFailsInvalidGraph(t *testing.T) {
	bad := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "service:app.Service", Kind: "not-a-kind", Name: "Service"}},
	}
	report := &conformance.Report{}
	conformance.Redaction(report, bad)
	err := report.Err()
	if err == nil {
		t.Fatal("Redaction accepted a graph that cannot be snapshotted")
	}
	if !strings.Contains(err.Error(), "Redaction") {
		t.Fatalf("Redaction failure = %q, want Redaction prefix", err)
	}
}

func TestAllRunsEveryCheck(t *testing.T) {
	bad := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "wrong:app.Service", Kind: intelligence.NodeService, Name: "Service"}},
		Edges: []intelligence.Edge{{
			From: "wrong:app.Service", Kind: intelligence.EdgeReferences,
			To: "wrong:missing", Confidence: intelligence.Declared, Evidence: "app/service.go:1",
		}},
	}
	report := &conformance.Report{}
	conformance.All(report, bad)
	err := report.Err()
	if err == nil {
		t.Fatal("All accepted a graph with a wrong prefix and a missing endpoint")
	}
	for _, name := range []string{"Validate", "IDPrefixes"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("All failure %q does not mention %s", err, name)
		}
	}
}

func TestFrameworkFreeAcceptsRegularModule(t *testing.T) {
	dir := t.TempDir()
	mod := `module example.com/adapter

go 1.27
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := conformance.FrameworkFree(dir); err != nil {
		t.Fatalf("FrameworkFree rejected a module without the framework: %v", err)
	}
}

func TestIntelligenceModuleIsFrameworkFree(t *testing.T) {
	if err := conformance.FrameworkFree(".."); err != nil {
		t.Fatal(err)
	}
}

func TestFrameworkFreeRejectsFrameworkDistribution(t *testing.T) {
	dir := t.TempDir()
	mod := `module example.com/adapter

go 1.27

require github.com/concertalis/concertalis v0.1.0
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := conformance.FrameworkFree(dir); err == nil {
		t.Fatal("FrameworkFree accepted a module that requires the framework distribution")
	}
}

func TestFrameworkFreeRejectsFrameworkSubpackage(t *testing.T) {
	dir := t.TempDir()
	mod := `module example.com/adapter

go 1.27

require github.com/concertalis/concertalis/intelligence v0.1.0
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := conformance.FrameworkFree(dir); err == nil {
		t.Fatal("FrameworkFree accepted a module that requires a framework subpackage")
	}
}

func TestReportCollectsFailures(t *testing.T) {
	report := &conformance.Report{}
	report.Errorf("first")
	report.Errorf("second %d", 2)
	if err := report.Err(); err == nil {
		t.Fatal("report.Err returned nil after failures")
	} else if !strings.Contains(err.Error(), "first") || !strings.Contains(err.Error(), "second 2") {
		t.Fatalf("report.Err = %q, want both failures", err)
	}
	empty := &conformance.Report{}
	if err := empty.Err(); err != nil {
		t.Fatalf("empty report.Err = %v, want nil", err)
	}
}
