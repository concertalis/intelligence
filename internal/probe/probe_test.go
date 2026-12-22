package probe

import (
	"strings"
	"testing"
)

func TestParseNodeKind(t *testing.T) {
	t.Parallel()

	for _, kind := range nodeKinds {
		parsed, err := ParseNodeKind(kind.String())
		if err != nil {
			t.Fatalf("ParseNodeKind(%q): %v", kind.String(), err)
		}
		if parsed != kind {
			t.Errorf("ParseNodeKind(%q): got %v, want %v", kind.String(), parsed, kind)
		}
	}
	if _, err := ParseNodeKind("gadget"); err == nil {
		t.Error("ParseNodeKind(gadget): got nil, want an error")
	}
}

func TestParseEdgeKind(t *testing.T) {
	t.Parallel()

	for _, kind := range edgeKinds {
		parsed, err := ParseEdgeKind(kind.String())
		if err != nil {
			t.Fatalf("ParseEdgeKind(%q): %v", kind.String(), err)
		}
		if parsed != kind {
			t.Errorf("ParseEdgeKind(%q): got %v, want %v", kind.String(), parsed, kind)
		}
	}
	if _, err := ParseEdgeKind("touches"); err == nil {
		t.Error("ParseEdgeKind(touches): got nil, want an error")
	}
}

func TestParseConfidence(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		want Confidence
	}{
		{"verified static", VerifiedStatic},
		{"declared", Declared},
		{"observed runtime", ObservedRuntime},
		{"inferred", Inferred},
		{"unknown", Unknown},
	} {
		got, err := ParseConfidence(tc.name)
		if err != nil {
			t.Fatalf("ParseConfidence(%q): %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("ParseConfidence(%q): got %v, want %v", tc.name, got, tc.want)
		}
		if got.String() != tc.name {
			t.Errorf("String: got %q, want %q", got.String(), tc.name)
		}
	}
	if _, err := ParseConfidence("verified"); err == nil {
		t.Error("ParseConfidence(verified): got nil, want an error")
	}
	if Unknown <= VerifiedStatic {
		t.Error("confidence order: the categories must stay distinct and ordered by the vocabulary")
	}
}

func validGraph() Graph {
	return Graph{
		Nodes: []Node{
			{ID: "package:app", Kind: NodePackage, Name: "app"},
			{ID: "service:app.UserService", Kind: NodeService, Name: "UserService"},
			{ID: "route:GET /users", Kind: NodeRoute, Name: "GET /users"},
		},
		Edges: []Edge{
			{From: "route:GET /users", Kind: EdgeHandles, To: "service:app.UserService", Confidence: VerifiedStatic, Evidence: "internal/user/routes.go:12"},
			{From: "service:app.UserService", Kind: EdgeImports, To: "package:app", Confidence: Declared, Evidence: "go list -deps"},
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
		graph Graph
		want  ProblemKind
	}{
		{
			name:  "node without an id",
			graph: Graph{Nodes: []Node{{Kind: NodePackage}}},
			want:  InvalidNode,
		},
		{
			name: "unknown node kind",
			graph: Graph{Nodes: []Node{
				{ID: "x", Kind: "gadget", Name: "x"},
			}},
			want: InvalidNode,
		},
		{
			name: "duplicate node",
			graph: Graph{Nodes: []Node{
				{ID: "x", Kind: NodeSymbol, Name: "x"},
				{ID: "x", Kind: NodeSymbol, Name: "x"},
			}},
			want: DuplicateNode,
		},
		{
			name: "edge to a missing node",
			graph: Graph{
				Nodes: []Node{{ID: "x", Kind: NodeSymbol, Name: "x"}},
				Edges: []Edge{{From: "x", Kind: EdgeReferences, To: "y", Confidence: Inferred, Evidence: "guess"}},
			},
			want: MissingEndpoint,
		},
		{
			name: "unknown edge kind",
			graph: Graph{
				Nodes: []Node{{ID: "x", Kind: NodeSymbol, Name: "x"}},
				Edges: []Edge{{From: "x", Kind: "touches", To: "x", Confidence: Inferred, Evidence: "guess"}},
			},
			want: InvalidEdge,
		},
		{
			name: "missing confidence",
			graph: Graph{
				Nodes: []Node{{ID: "x", Kind: NodeSymbol, Name: "x"}},
				Edges: []Edge{{From: "x", Kind: EdgeReferences, To: "x", Evidence: "guess"}},
			},
			want: InvalidEdge,
		},
		{
			name: "missing evidence",
			graph: Graph{
				Nodes: []Node{{ID: "x", Kind: NodeSymbol, Name: "x"}},
				Edges: []Edge{{From: "x", Kind: EdgeReferences, To: "x", Confidence: Inferred}},
			},
			want: MissingEvidence,
		},
		{
			name: "duplicate edge",
			graph: Graph{
				Nodes: []Node{{ID: "x", Kind: NodeSymbol, Name: "x"}},
				Edges: []Edge{
					{From: "x", Kind: EdgeReferences, To: "x", Confidence: Inferred, Evidence: "a"},
					{From: "x", Kind: EdgeReferences, To: "x", Confidence: Inferred, Evidence: "b"},
				},
			},
			want: InvalidEdge,
		},
	}

	for _, tc := range cases {
		problems := tc.graph.Validate()
		if problems == nil {
			t.Errorf("%s: got nil problems", tc.name)
			continue
		}
		found := false
		for _, problem := range problems {
			if problem.Kind == tc.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: %v does not contain %s", tc.name, problems, tc.want)
		}
	}
}

func TestGraphValidateDeterministic(t *testing.T) {
	t.Parallel()

	graph := Graph{
		Nodes: []Node{{ID: "x", Kind: NodeSymbol, Name: "x"}},
		Edges: []Edge{
			{From: "x", Kind: EdgeReferences, To: "missing-b", Confidence: Inferred, Evidence: "a"},
			{From: "x", Kind: EdgeReferences, To: "missing-a", Confidence: Inferred, Evidence: "a"},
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

	err := (&ValidationError{Field: "node.kind", Problem: "unknown"}).Error()
	if !strings.Contains(err, "node.kind") {
		t.Errorf("Error: got %q", err)
	}
	if got := (Problems{}).Error(); got != "" {
		t.Errorf("Error on an empty slice: got %q, want an empty string", got)
	}
}
