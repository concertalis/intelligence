package conformance

import (
	"strings"
	"testing"

	"github.com/concertalis/intelligence"
)

func TestSnapshotsDetectsShuffledHashMismatch(t *testing.T) {
	graph := FixtureGraph()
	calls := 0
	build := func(g intelligence.Graph, meta intelligence.SnapshotMetadata) (intelligence.Snapshot, error) {
		calls++
		hash := "sha256:canonical"
		if calls >= 3 {
			hash = "sha256:shuffled"
		}
		return intelligence.Snapshot{Hash: hash}, nil
	}
	report := &Report{}
	snapshots(report, graph, build)
	err := report.Err()
	if err == nil {
		t.Fatal("snapshots accepted a snapshot hash that changed after shuffling")
	}
	if !strings.Contains(err.Error(), "shuffled") || !strings.Contains(err.Error(), "sha256:canonical") {
		t.Fatalf("failure = %q, want the shuffled hash mismatch", err)
	}
}

func TestSnapshotsDetectsRepeatedHashMismatch(t *testing.T) {
	graph := FixtureGraph()
	calls := 0
	build := func(g intelligence.Graph, meta intelligence.SnapshotMetadata) (intelligence.Snapshot, error) {
		calls++
		hash := "sha256:first"
		if calls >= 2 {
			hash = "sha256:second"
		}
		return intelligence.Snapshot{Hash: hash}, nil
	}
	report := &Report{}
	snapshots(report, graph, build)
	if report.Err() == nil {
		t.Fatal("snapshots accepted two different hashes for the same graph")
	}
}

func TestRedactionDetectsLeakedSecret(t *testing.T) {
	graph := FixtureGraph()
	build := func(g intelligence.Graph, meta intelligence.SnapshotMetadata) (intelligence.Snapshot, error) {
		return intelligence.Snapshot{Graph: g}, nil
	}
	report := &Report{}
	redaction(report, graph, build)
	err := report.Err()
	if err == nil {
		t.Fatal("redaction accepted a snapshot that kept the injected secret")
	}
	if !strings.Contains(err.Error(), "node name") || !strings.Contains(err.Error(), "edge evidence") {
		t.Fatalf("failure = %q, want both node name and edge evidence leaks", err)
	}
}
