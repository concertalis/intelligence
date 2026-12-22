package query_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/analyze"
	"github.com/concertalis/intelligence/ingest"
	"github.com/concertalis/intelligence/query"
)

const httpFixtureGoMod = `module example.com/shop

go 1.27
`

const httpFixtureUsers = `package users

import "context"

type GetUserRequest struct {
	ID string
}

type UserResponse struct {
	ID string
}

func GetUser(ctx context.Context, in GetUserRequest) (UserResponse, error) {
	return UserResponse{ID: in.ID}, nil
}

func ListUsers(ctx context.Context, in GetUserRequest) (UserResponse, error) {
	return UserResponse{ID: in.ID}, nil
}
`

const httpRoutesGraph = `{
  "schema_version": 1,
  "nodes": [
    {"schema_version": 1, "id": "route:users.get", "kind": "route", "name": "users.get", "source": {"file": "users/routes.go", "start_line": 12, "start_column": 1, "end_line": 12, "end_column": 2}, "evidence": "declared"},
    {"schema_version": 1, "id": "route:users.list", "kind": "route", "name": "users.list", "source": {"file": "users/routes.go", "start_line": 20, "start_column": 1, "end_line": 20, "end_column": 2}, "evidence": "declared"},
    {"schema_version": 1, "id": "handler:example.com/shop/users.GetUser", "kind": "handler", "name": "example.com/shop/users.GetUser", "evidence": "declared"},
    {"schema_version": 1, "id": "handler:example.com/shop/users.ListUsers", "kind": "handler", "name": "example.com/shop/users.ListUsers", "evidence": "declared"},
    {"schema_version": 1, "id": "dto:users.GetUserRequest", "kind": "DTO", "name": "users.GetUserRequest", "evidence": "declared"},
    {"schema_version": 1, "id": "dto:users.UserResponse", "kind": "DTO", "name": "users.UserResponse", "evidence": "declared"},
    {"schema_version": 1, "id": "permission:users.read", "kind": "permission", "name": "users.read", "evidence": "declared"}
  ],
  "edges": [
    {"from": "route:users.get", "kind": "handles", "to": "handler:example.com/shop/users.GetUser", "confidence": "declared", "evidence": "users/routes.go:12 registers users.get"},
    {"from": "route:users.get", "kind": "accepts", "to": "dto:users.GetUserRequest", "confidence": "declared", "evidence": "users/routes.go:12 registers users.get"},
    {"from": "route:users.get", "kind": "returns", "to": "dto:users.UserResponse", "confidence": "declared", "evidence": "users/routes.go:12 registers users.get"},
    {"from": "route:users.get", "kind": "authorizes", "to": "permission:users.read", "confidence": "declared", "evidence": "users/routes.go:12 registers users.get"},
    {"from": "route:users.list", "kind": "handles", "to": "handler:example.com/shop/users.ListUsers", "confidence": "declared", "evidence": "users/routes.go:20 registers users.list"},
    {"from": "route:users.list", "kind": "accepts", "to": "dto:users.GetUserRequest", "confidence": "declared", "evidence": "users/routes.go:20 registers users.list"},
    {"from": "route:users.list", "kind": "returns", "to": "dto:users.UserResponse", "confidence": "declared", "evidence": "users/routes.go:20 registers users.list"},
    {"from": "route:users.list", "kind": "authorizes", "to": "permission:users.read", "confidence": "declared", "evidence": "users/routes.go:20 registers users.list"}
  ]
}`

func writeHTTPFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":         httpFixtureGoMod,
		"users/users.go": httpFixtureUsers,
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func stringSet(ids []string) map[string]struct{} {
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out
}

// TestHTTPHandlerLinksToAnalyzedCode checks the whole path from an http graph
// through the analyzer and Merge into RouteTrace and Impact.
func TestHTTPHandlerLinksToAnalyzedCode(t *testing.T) {
	t.Parallel()

	dir := writeHTTPFixture(t)
	analyzed, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if !analyzed.Complete() {
		t.Fatalf("Analyze errors: %v", analyzed.Errors)
	}
	httpResult, err := ingest.Load(ingest.Source{
		Component: ingest.ComponentHTTP,
		Name:      "users/routes.json",
		Data:      []byte(httpRoutesGraph),
	})
	if err != nil {
		t.Fatalf("Load http: %v", err)
	}
	if len(httpResult.Errors) != 0 {
		t.Fatalf("Load http errors: %v", httpResult.Errors)
	}
	merged, err := ingest.Merge(analyzed.Graph, httpResult.Graph)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(merged.Errors) != 0 {
		t.Fatalf("Merge errors: %v", merged.Errors)
	}
	if problems := merged.Graph.Validate(); problems != nil {
		t.Fatalf("merged graph invalid: %v", problems)
	}
	handlerID := "handler:example.com/shop/users.GetUser"
	symbolID := "symbol:example.com/shop/users.GetUser"
	linked := false
	for _, edge := range merged.Graph.Edges {
		if edge.From == handlerID && edge.Kind == intelligence.EdgeReferences && edge.To == symbolID {
			linked = true
			if edge.Confidence != intelligence.Declared {
				t.Errorf("handler link confidence = %s, want declared", edge.Confidence)
			}
			if edge.Evidence == "" {
				t.Error("handler link has empty evidence")
			}
		}
	}
	if !linked {
		t.Fatalf("Merge did not add references edge %s -> %s", handlerID, symbolID)
	}

	index := mustIndex(t, buildSnapshot(t, merged.Graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})

	trace, err := index.RouteTrace("route:users.get", query.Options{Depth: 5})
	if err != nil {
		t.Fatalf("RouteTrace: %v", err)
	}
	traceIDs := stringSet(itemIDs(trace.Items))
	for _, want := range []string{
		"route:users.get",
		handlerID,
		symbolID,
		"package:example.com/shop/users",
		"dto:users.GetUserRequest",
		"dto:users.UserResponse",
		"permission:users.read",
	} {
		if _, ok := traceIDs[want]; !ok {
			t.Errorf("RouteTrace missing %q; items = %v", want, itemIDs(trace.Items))
		}
	}
	for _, unwanted := range []string{
		"route:users.list",
		"handler:example.com/shop/users.ListUsers",
		"symbol:example.com/shop/users.ListUsers",
	} {
		if _, ok := traceIDs[unwanted]; ok {
			t.Errorf("RouteTrace includes sibling %q; items = %v", unwanted, itemIDs(trace.Items))
		}
	}
	if !trace.Coverage.Complete || len(trace.Coverage.Reasons) != 0 {
		t.Errorf("RouteTrace coverage = %+v, want complete with no reasons", trace.Coverage)
	}

	impactSymbol, err := index.Impact(symbolID, query.Options{Depth: 5})
	if err != nil {
		t.Fatalf("Impact symbol: %v", err)
	}
	symbolImpactIDs := stringSet(itemIDs(impactSymbol.Items))
	if _, ok := symbolImpactIDs["route:users.get"]; !ok {
		t.Errorf("Impact from handler symbol %s missing route:users.get; items = %v", symbolID, itemIDs(impactSymbol.Items))
	}
	if _, ok := symbolImpactIDs["route:users.list"]; ok {
		t.Errorf("Impact from handler symbol %s reached sibling route:users.list; items = %v", symbolID, itemIDs(impactSymbol.Items))
	}

	for _, start := range []string{"dto:users.GetUserRequest", "dto:users.UserResponse", "permission:users.read"} {
		impact, impactErr := index.Impact(start, query.Options{Depth: 2})
		if impactErr != nil {
			t.Fatalf("Impact %s: %v", start, impactErr)
		}
		got := stringSet(itemIDs(impact.Items))
		for _, want := range []string{"route:users.get", "route:users.list"} {
			if _, ok := got[want]; !ok {
				t.Errorf("Impact from %s missing %s; items = %v", start, want, itemIDs(impact.Items))
			}
		}
	}
}
