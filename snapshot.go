package intelligence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/concertalis/contracts"
)

// SnapshotMetadata is the analysis target recorded in a snapshot header.
//
//nolint:govet // fieldalignment: the wire order is the contract
type SnapshotMetadata struct {
	SchemaVersion         contracts.SchemaVersion `json:"schema_version"`
	GOOS                  string                  `json:"goos"`
	GOARCH                string                  `json:"goarch"`
	BuildTags             []string                `json:"build_tags"`
	WorkspaceReplacements []string                `json:"workspace_replacements,omitempty"`
	GeneratedFiles        []string                `json:"generated_files,omitempty"`
}

// Snapshot is a redacted, content-addressed graph.
//
// Metadata carries the analysis target, Graph carries the redacted graph in
// canonical order and Hash is the SHA-256 of the canonical metadata and graph
// encoding.
type Snapshot struct {
	Metadata SnapshotMetadata `json:"metadata"`
	Hash     string           `json:"hash"`
	Graph    Graph            `json:"graph"`
}

type snapshotPayload struct {
	Metadata SnapshotMetadata `json:"metadata"`
	Graph    Graph            `json:"graph"`
}

// BuildSnapshot redacts g, orders the graph canonically and returns a
// content-addressed snapshot recording meta. The input graph is not modified.
//
// An empty SchemaVersion defaults to SchemaVersion(), an empty GOOS or GOARCH
// defaults to the current runtime, and metadata lists are sorted and
// deduplicated. The graph must validate after redaction.
func BuildSnapshot(g Graph, meta SnapshotMetadata) (Snapshot, error) {
	metadata, err := canonicalMetadata(meta)
	if err != nil {
		return Snapshot{}, err
	}
	graph := canonicalGraph(redactGraph(g))
	if problems := graph.Validate(); problems != nil {
		return Snapshot{}, fmt.Errorf("intelligence: snapshot graph is invalid: %w", problems)
	}
	payload := snapshotPayload{Metadata: metadata, Graph: graph}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return Snapshot{}, fmt.Errorf("intelligence: marshal snapshot payload: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return Snapshot{
		Metadata: metadata,
		Hash:     "sha256:" + hex.EncodeToString(sum[:]),
		Graph:    graph,
	}, nil
}

func canonicalMetadata(meta SnapshotMetadata) (SnapshotMetadata, error) {
	if meta.SchemaVersion == (contracts.SchemaVersion{}) {
		meta.SchemaVersion = SchemaVersion()
	}
	if meta.GOOS == "" {
		meta.GOOS = runtime.GOOS
	}
	if meta.GOARCH == "" {
		meta.GOARCH = runtime.GOARCH
	}
	meta.GOOS = redactString(meta.GOOS)
	meta.GOARCH = redactString(meta.GOARCH)
	meta.BuildTags = canonicalStrings(meta.BuildTags, true)
	meta.WorkspaceReplacements = canonicalStrings(meta.WorkspaceReplacements, false)
	meta.GeneratedFiles = canonicalStrings(meta.GeneratedFiles, false)
	if err := meta.SchemaVersion.Validate(); err != nil {
		return SnapshotMetadata{}, fmt.Errorf("intelligence: snapshot schema version: %w", err)
	}
	return meta, nil
}

func canonicalStrings(values []string, redact bool) []string {
	if len(values) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if redact {
			value = redactString(value)
		}
		out = append(out, value)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out
}

func canonicalGraph(graph Graph) Graph {
	slices.SortFunc(graph.Nodes, func(a, b Node) int {
		if c := strings.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	slices.SortFunc(graph.Edges, func(a, b Edge) int {
		if c := strings.Compare(a.From, b.From); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.Kind), string(b.Kind)); c != 0 {
			return c
		}
		if c := strings.Compare(a.To, b.To); c != 0 {
			return c
		}
		if a.Confidence != b.Confidence {
			if a.Confidence < b.Confidence {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Evidence, b.Evidence)
	})
	return graph
}
