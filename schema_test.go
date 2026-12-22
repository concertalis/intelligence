package intelligence_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/concertalis/intelligence"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func marshalIndent(t *testing.T, value any) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := json.MarshalWrite(&buffer, value, jsontext.WithIndent("  ")); err != nil {
		t.Fatalf("marshal: %v", err)
	}
	buffer.WriteByte('\n')
	return buffer.Bytes()
}

func TestSchemaGolden(t *testing.T) {
	t.Parallel()

	got := marshalIndent(t, intelligence.Schema())
	path := filepath.Join("testdata", "schema.golden.json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("schema does not match %s\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

func TestSchemaIsByteStable(t *testing.T) {
	t.Parallel()

	first := marshalIndent(t, intelligence.Schema())
	second := marshalIndent(t, intelligence.Schema())
	if !bytes.Equal(first, second) {
		t.Fatal("schema JSON is not byte-stable across two calls")
	}
}

func TestSchemaVocabulary(t *testing.T) {
	t.Parallel()

	doc := intelligence.Schema()
	if doc.SchemaVersion != intelligence.SchemaVersion() {
		t.Errorf("schema version = %v, want %v", doc.SchemaVersion, intelligence.SchemaVersion())
	}
	if len(doc.NodeKinds) != 26 {
		t.Errorf("node kinds = %d, want 26", len(doc.NodeKinds))
	}
	if len(doc.EdgeKinds) != 20 {
		t.Errorf("edge kinds = %d, want 20", len(doc.EdgeKinds))
	}
	if len(doc.ConfidenceCategories) != 5 {
		t.Errorf("confidence categories = %d, want 5", len(doc.ConfidenceCategories))
	}
	if len(doc.ProblemKinds) != 5 {
		t.Errorf("problem kinds = %d, want 5", len(doc.ProblemKinds))
	}

	prefixes := map[intelligence.NodeKind]string{
		intelligence.NodePackage:          "package",
		intelligence.NodeDTO:              "dto",
		intelligence.NodeConfigKey:        "config-key",
		intelligence.NodeTranslationKey:   "translation-key",
		intelligence.NodeExternalResource: "external-resource",
	}
	for _, entry := range doc.NodeKinds {
		parsed, err := intelligence.ParseNodeKind(entry.Kind.String())
		if err != nil {
			t.Fatalf("ParseNodeKind(%q): %v", entry.Kind, err)
		}
		if parsed != entry.Kind {
			t.Errorf("ParseNodeKind(%q) = %v", entry.Kind, parsed)
		}
		if want, ok := prefixes[entry.Kind]; ok && entry.IDPrefix != want {
			t.Errorf("%s ID prefix = %q, want %q", entry.Kind, entry.IDPrefix, want)
		}
	}
	slices.SortFunc(doc.NodeKinds, func(a, b intelligence.SchemaNodeKind) int {
		return strings.Compare(string(a.Kind), string(b.Kind))
	})
	for i := 1; i < len(doc.NodeKinds); i++ {
		if doc.NodeKinds[i].Kind == doc.NodeKinds[i-1].Kind {
			t.Errorf("duplicate node kind %q", doc.NodeKinds[i].Kind)
		}
	}

	for _, kind := range doc.EdgeKinds {
		parsed, err := intelligence.ParseEdgeKind(kind.String())
		if err != nil {
			t.Fatalf("ParseEdgeKind(%q): %v", kind, err)
		}
		if parsed != kind {
			t.Errorf("ParseEdgeKind(%q) = %v", kind, parsed)
		}
	}
	for _, name := range doc.ConfidenceCategories {
		if _, err := intelligence.ParseConfidence(name); err != nil {
			t.Errorf("ParseConfidence(%q): %v", name, err)
		}
	}
}

func TestParseRejectsUnknownKinds(t *testing.T) {
	t.Parallel()

	if _, err := intelligence.ParseNodeKind("gadget"); err == nil {
		t.Error("ParseNodeKind(gadget): got nil, want an error")
	}
	if _, err := intelligence.ParseEdgeKind("touches"); err == nil {
		t.Error("ParseEdgeKind(touches): got nil, want an error")
	}
	if _, err := intelligence.ParseConfidence("verified"); err == nil {
		t.Error("ParseConfidence(verified): got nil, want an error")
	}
}

func TestConfidenceJSON(t *testing.T) {
	t.Parallel()

	for _, confidence := range []intelligence.Confidence{
		intelligence.VerifiedStatic,
		intelligence.Declared,
		intelligence.ObservedRuntime,
		intelligence.Inferred,
		intelligence.Unknown,
	} {
		data, err := json.Marshal(confidence)
		if err != nil {
			t.Fatalf("marshal %v: %v", confidence, err)
		}
		if string(data) != `"`+confidence.String()+`"` {
			t.Errorf("marshal %v = %s, want quoted name", confidence, data)
		}
		var parsed intelligence.Confidence
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("unmarshal %s: %v", data, err)
		}
		if parsed != confidence {
			t.Errorf("unmarshal %s = %v, want %v", data, parsed, confidence)
		}
	}
	var invalid intelligence.Confidence
	if err := json.Unmarshal([]byte(`"guess"`), &invalid); err == nil {
		t.Error("unmarshal unknown confidence: got nil, want an error")
	}
}

func validGraph() intelligence.Graph {
	return intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "package:app", Kind: intelligence.NodePackage, Name: "app"},
			{ID: "service:app.UserService", Kind: intelligence.NodeService, Name: "UserService"},
			{ID: "route:GET /users", Kind: intelligence.NodeRoute, Name: "GET /users"},
		},
		Edges: []intelligence.Edge{
			{
				From: "route:GET /users", Kind: intelligence.EdgeHandles,
				To: "service:app.UserService", Confidence: intelligence.VerifiedStatic,
				Evidence: "internal/user/routes.go:12",
			},
			{
				From: "service:app.UserService", Kind: intelligence.EdgeImports,
				To: "package:app", Confidence: intelligence.Declared,
				Evidence: "go list -deps",
			},
		},
	}
}

func TestGraphValidate(t *testing.T) {
	t.Parallel()

	if problems := validGraph().Validate(); problems != nil {
		t.Fatalf("Validate on a sound graph: %v", problems)
	}
}

func TestGraphProblems(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		graph intelligence.Graph
		want  intelligence.ProblemKind
	}{
		{
			name:  "node without an id",
			graph: intelligence.Graph{Nodes: []intelligence.Node{{Kind: intelligence.NodePackage}}},
			want:  intelligence.InvalidNode,
		},
		{
			name: "unknown node kind",
			graph: intelligence.Graph{Nodes: []intelligence.Node{
				{ID: "x", Kind: "gadget", Name: "x"},
			}},
			want: intelligence.InvalidNode,
		},
		{
			name: "duplicate node",
			graph: intelligence.Graph{Nodes: []intelligence.Node{
				{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"},
				{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"},
			}},
			want: intelligence.DuplicateNode,
		},
		{
			name: "edge to a missing node",
			graph: intelligence.Graph{
				Nodes: []intelligence.Node{{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"}},
				Edges: []intelligence.Edge{{
					From: "x", Kind: intelligence.EdgeReferences, To: "y",
					Confidence: intelligence.Inferred, Evidence: "guess",
				}},
			},
			want: intelligence.MissingEndpoint,
		},
		{
			name: "unknown edge kind",
			graph: intelligence.Graph{
				Nodes: []intelligence.Node{{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"}},
				Edges: []intelligence.Edge{{
					From: "x", Kind: "touches", To: "x",
					Confidence: intelligence.Inferred, Evidence: "guess",
				}},
			},
			want: intelligence.InvalidEdge,
		},
		{
			name: "missing confidence",
			graph: intelligence.Graph{
				Nodes: []intelligence.Node{{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"}},
				Edges: []intelligence.Edge{{
					From: "x", Kind: intelligence.EdgeReferences, To: "x", Evidence: "guess",
				}},
			},
			want: intelligence.InvalidEdge,
		},
		{
			name: "missing evidence",
			graph: intelligence.Graph{
				Nodes: []intelligence.Node{{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"}},
				Edges: []intelligence.Edge{{
					From: "x", Kind: intelligence.EdgeReferences, To: "x",
					Confidence: intelligence.Inferred,
				}},
			},
			want: intelligence.MissingEvidence,
		},
		{
			name: "duplicate edge",
			graph: intelligence.Graph{
				Nodes: []intelligence.Node{{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"}},
				Edges: []intelligence.Edge{
					{From: "x", Kind: intelligence.EdgeReferences, To: "x", Confidence: intelligence.Inferred, Evidence: "a"},
					{From: "x", Kind: intelligence.EdgeReferences, To: "x", Confidence: intelligence.Inferred, Evidence: "b"},
				},
			},
			want: intelligence.InvalidEdge,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			problems := tc.graph.Validate()
			if problems == nil {
				t.Fatalf("got nil problems")
			}
			found := false
			for _, problem := range problems {
				if problem.Kind == tc.want {
					found = true
				}
			}
			if !found {
				t.Errorf("%v does not contain %s", problems, tc.want)
			}
		})
	}
}

func TestGraphValidateDeterministic(t *testing.T) {
	t.Parallel()

	graph := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "x", Kind: intelligence.NodeSymbol, Name: "x"}},
		Edges: []intelligence.Edge{
			{From: "x", Kind: intelligence.EdgeReferences, To: "missing-b", Confidence: intelligence.Inferred, Evidence: "a"},
			{From: "x", Kind: intelligence.EdgeReferences, To: "missing-a", Confidence: intelligence.Inferred, Evidence: "a"},
		},
	}
	first := graph.Validate().Error()
	second := graph.Validate().Error()
	if first != second {
		t.Errorf("Validate is not deterministic:\n%s\n---\n%s", first, second)
	}
	if !strings.Contains(first, "graph problems:") {
		t.Errorf("Error: got %q", first)
	}
}

func TestValidationError(t *testing.T) {
	t.Parallel()

	err := (&intelligence.ValidationError{Field: "node.kind", Problem: "unknown"}).Error()
	if !strings.Contains(err, "node.kind") {
		t.Errorf("Error: got %q", err)
	}
	if got := (intelligence.Problems{}).Error(); got != "" {
		t.Errorf("Error on an empty slice: got %q, want an empty string", got)
	}
}

//nolint:govet // fieldalignment: the fixture layout mirrors the golden wire order
type goldenDocument struct {
	SchemaVersion int `json:"schema_version"`
	Nodes         []struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"nodes"`
	Edges []struct {
		From       string `json:"from"`
		Kind       string `json:"kind"`
		To         string `json:"to"`
		Confidence string `json:"confidence"`
		Evidence   string `json:"evidence"`
	} `json:"edges"`
}

func TestContainerGoldenUsesAcceptedVocabulary(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("testdata", "container-two-bindings.golden.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var doc goldenDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if doc.SchemaVersion != int(intelligence.SchemaVersion().Major) {
		t.Errorf("fixture schema_version = %d, want %d", doc.SchemaVersion, intelligence.SchemaVersion().Major)
	}
	if len(doc.Nodes) == 0 || len(doc.Edges) == 0 {
		t.Fatal("fixture has no nodes or no edges")
	}

	graph := intelligence.Graph{
		Nodes: make([]intelligence.Node, 0, len(doc.Nodes)),
		Edges: make([]intelligence.Edge, 0, len(doc.Edges)),
	}
	ids := make(map[string]struct{}, len(doc.Nodes))
	for _, node := range doc.Nodes {
		if node.ID == "" {
			t.Errorf("node %q has no id", node.Name)
		}
		kind, err := intelligence.ParseNodeKind(node.Kind)
		if err != nil {
			t.Errorf("node %q: %v", node.ID, err)
			continue
		}
		if !strings.HasPrefix(node.ID, kind.IDPrefix()+":") {
			t.Errorf("node %q: kind %s wants prefix %s:", node.ID, kind, kind.IDPrefix())
		}
		ids[node.ID] = struct{}{}
		graph.Nodes = append(graph.Nodes, intelligence.Node{ID: node.ID, Kind: kind, Name: node.Name})
	}
	for _, edge := range doc.Edges {
		kind, err := intelligence.ParseEdgeKind(edge.Kind)
		if err != nil {
			t.Errorf("edge %s -> %s: %v", edge.From, edge.To, err)
			continue
		}
		confidence, err := intelligence.ParseConfidence(edge.Confidence)
		if err != nil {
			t.Errorf("edge %s -> %s: %v", edge.From, edge.To, err)
			continue
		}
		graph.Edges = append(graph.Edges, intelligence.Edge{
			From: edge.From, Kind: kind, To: edge.To,
			Confidence: confidence, Evidence: edge.Evidence,
		})
	}
	if problems := graph.Validate(); problems != nil {
		t.Errorf("fixture graph does not validate: %v", problems)
	}
}
