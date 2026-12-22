package query_test

import (
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
)

func buildSnapshot(t *testing.T, graph intelligence.Graph, meta intelligence.SnapshotMetadata) intelligence.Snapshot {
	t.Helper()
	snapshot, err := intelligence.BuildSnapshot(graph, meta)
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	return snapshot
}

func mustIndex(t *testing.T, snapshot intelligence.Snapshot, coverage query.Coverage) *query.Index {
	t.Helper()
	index, err := query.New(snapshot, coverage)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return index
}

func graphNode(id string, kind intelligence.NodeKind) intelligence.Node {
	return intelligence.Node{ID: id, Kind: kind, Name: id}
}

func graphEdge(from string, kind intelligence.EdgeKind, to, evidence string) intelligence.Edge {
	return intelligence.Edge{From: from, Kind: kind, To: to, Confidence: intelligence.Declared, Evidence: evidence}
}

func checkCoverage(t *testing.T, label string, got, want query.Coverage) {
	t.Helper()
	if got.Complete != want.Complete {
		t.Errorf("%s coverage Complete = %v, want %v", label, got.Complete, want.Complete)
	}
	if len(got.Reasons) != len(want.Reasons) {
		t.Fatalf("%s coverage Reasons = %q, want %q", label, got.Reasons, want.Reasons)
	}
	for i := range want.Reasons {
		if got.Reasons[i] != want.Reasons[i] {
			t.Errorf("%s coverage Reasons[%d] = %q, want %q", label, i, got.Reasons[i], want.Reasons[i])
		}
	}
}

func itemIDs(items []query.Item) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.Node.ID)
	}
	return ids
}

func checkItemEdge(t *testing.T, item query.Item, want *intelligence.Edge) {
	t.Helper()
	if want == nil {
		if item.Edge != nil {
			t.Errorf("item %s Edge = %+v, want nil", item.Node.ID, *item.Edge)
		}
		return
	}
	if item.Edge == nil {
		t.Fatalf("item %s Edge = nil, want %+v", item.Node.ID, *want)
	}
	if !reflect.DeepEqual(*item.Edge, *want) {
		t.Errorf("item %s Edge = %+v, want %+v", item.Node.ID, *item.Edge, *want)
	}
}

func TestNewValidation(t *testing.T) {
	t.Run("invalid graph", func(t *testing.T) {
		badGraph := intelligence.Graph{
			Nodes: []intelligence.Node{
				graphNode("package:a", intelligence.NodePackage),
				graphNode("package:a", intelligence.NodePackage),
			},
		}
		_, err := query.New(intelligence.Snapshot{Hash: "sha256:abc", Graph: badGraph}, query.Coverage{})
		if err == nil {
			t.Fatal("New accepted a graph with duplicate nodes")
		}
	})

	t.Run("missing endpoint graph", func(t *testing.T) {
		badGraph := intelligence.Graph{
			Nodes: []intelligence.Node{graphNode("package:a", intelligence.NodePackage)},
			Edges: []intelligence.Edge{graphEdge("package:a", intelligence.EdgeReferences, "symbol:missing", "line 1")},
		}
		_, err := query.New(intelligence.Snapshot{Hash: "sha256:abc", Graph: badGraph}, query.Coverage{})
		if err == nil {
			t.Fatal("New accepted a graph with a missing endpoint")
		}
	})

	t.Run("empty hash", func(t *testing.T) {
		snapshot := buildSnapshot(t, intelligence.Graph{
			Nodes: []intelligence.Node{graphNode("package:a", intelligence.NodePackage)},
		}, intelligence.SnapshotMetadata{})
		snapshot.Hash = ""
		if _, err := query.New(snapshot, query.Coverage{}); err == nil {
			t.Fatal("New accepted an empty snapshot hash")
		}
	})

	t.Run("whitespace hash", func(t *testing.T) {
		snapshot := buildSnapshot(t, intelligence.Graph{
			Nodes: []intelligence.Node{graphNode("package:a", intelligence.NodePackage)},
		}, intelligence.SnapshotMetadata{})
		snapshot.Hash = "   "
		if _, err := query.New(snapshot, query.Coverage{}); err == nil {
			t.Fatal("New accepted a whitespace snapshot hash")
		}
	})

	t.Run("valid snapshot and cloned coverage", func(t *testing.T) {
		snapshot := buildSnapshot(t, intelligence.Graph{
			Nodes: []intelligence.Node{graphNode("package:a", intelligence.NodePackage)},
		}, intelligence.SnapshotMetadata{})
		coverage := query.Coverage{Complete: false, Reasons: []string{"package example.com/x did not load", "http edges missing"}}
		index, err := query.New(snapshot, coverage)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		coverage.Reasons[0] = "mutated after New"
		coverage.Complete = true
		result, err := index.Overview(query.Options{})
		if err != nil {
			t.Fatalf("Overview: %v", err)
		}
		checkCoverage(t, "Overview", result.Coverage, query.Coverage{
			Complete: false,
			Reasons:  []string{"package example.com/x did not load", "http edges missing"},
		})
	})
}

func TestBoundsAndDefaults(t *testing.T) {
	chain := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
			graphNode("symbol:c", intelligence.NodeSymbol),
			graphNode("symbol:d", intelligence.NodeSymbol),
			graphNode("symbol:e", intelligence.NodeSymbol),
		},
		Edges: []intelligence.Edge{
			graphEdge("symbol:a", intelligence.EdgeReferences, "symbol:b", "a uses b"),
			graphEdge("symbol:b", intelligence.EdgeReferences, "symbol:c", "b uses c"),
			graphEdge("symbol:c", intelligence.EdgeReferences, "symbol:d", "c uses d"),
			graphEdge("symbol:d", intelligence.EdgeReferences, "symbol:e", "d uses e"),
		},
	}
	index := mustIndex(t, buildSnapshot(t, chain, intelligence.SnapshotMetadata{}), query.Coverage{})

	t.Run("bad bounds", func(t *testing.T) {
		cases := []struct {
			name string
			opts query.Options
		}{
			{"negative depth", query.Options{Depth: -1}},
			{"depth over max", query.Options{Depth: query.MaxDepth + 1}},
			{"negative page size", query.Options{PageSize: -1}},
			{"page size over max", query.Options{PageSize: query.MaxPageSize + 1}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := index.Dependencies("symbol:a", query.Forward, tc.opts); err == nil {
					t.Fatalf("Dependencies accepted %s", tc.name)
				}
				if _, err := index.Overview(tc.opts); err == nil {
					t.Fatalf("Overview accepted %s", tc.name)
				}
			})
		}
	})

	t.Run("maximum bounds accepted", func(t *testing.T) {
		result, err := index.Dependencies("symbol:a", query.Forward, query.Options{Depth: query.MaxDepth, PageSize: query.MaxPageSize})
		if err != nil {
			t.Fatalf("Dependencies: %v", err)
		}
		if got := len(result.Items); got != 4 {
			t.Fatalf("got %d items, want 4", got)
		}
	})

	t.Run("default depth", func(t *testing.T) {
		result, err := index.Dependencies("symbol:a", query.Forward, query.Options{})
		if err != nil {
			t.Fatalf("Dependencies: %v", err)
		}
		want := []string{"symbol:b", "symbol:c", "symbol:d"}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		if !result.TruncatedByDepth || !result.Truncated {
			t.Errorf("TruncatedByDepth = %v, Truncated = %v, want both true", result.TruncatedByDepth, result.Truncated)
		}
		if result.NextCursor != "" {
			t.Errorf("NextCursor = %q, want empty", result.NextCursor)
		}
	})

	t.Run("default page size", func(t *testing.T) {
		graph := intelligence.Graph{Nodes: []intelligence.Node{graphNode("package:root", intelligence.NodePackage)}}
		for i := range query.DefaultPageSize + 5 {
			id := "symbol:s" + string(rune('a'+i/26)) + string(rune('a'+i%26))
			graph.Nodes = append(graph.Nodes, graphNode(id, intelligence.NodeSymbol))
			graph.Edges = append(graph.Edges, graphEdge("package:root", intelligence.EdgeDeclares, id, "root declares "+id))
		}
		bigIndex := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})
		first, err := bigIndex.Dependencies("package:root", query.Forward, query.Options{Depth: 1})
		if err != nil {
			t.Fatalf("Dependencies first page: %v", err)
		}
		if len(first.Items) != query.DefaultPageSize {
			t.Fatalf("first page has %d items, want %d", len(first.Items), query.DefaultPageSize)
		}
		if first.NextCursor == "" {
			t.Fatal("first page NextCursor is empty, want a cursor")
		}
		if !first.TruncatedBySize || !first.Truncated {
			t.Errorf("first page TruncatedBySize = %v, Truncated = %v, want both true", first.TruncatedBySize, first.Truncated)
		}
		second, err := bigIndex.Dependencies("package:root", query.Forward, query.Options{Depth: 1, Cursor: first.NextCursor})
		if err != nil {
			t.Fatalf("Dependencies second page: %v", err)
		}
		if len(second.Items) != 5 {
			t.Fatalf("second page has %d items, want 5", len(second.Items))
		}
		if second.NextCursor != "" {
			t.Errorf("second page NextCursor = %q, want empty", second.NextCursor)
		}
		if second.TruncatedBySize || second.Truncated {
			t.Errorf("second page TruncatedBySize = %v, Truncated = %v, want false", second.TruncatedBySize, second.Truncated)
		}
	})

	t.Run("invalid direction", func(t *testing.T) {
		if _, err := index.Dependencies("symbol:a", query.Direction("sideways"), query.Options{}); err == nil {
			t.Fatal("Dependencies accepted an unknown direction")
		}
	})
}

func TestCoverageClonedAndRepeated(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:p", intelligence.NodePackage),
			graphNode("symbol:s", intelligence.NodeSymbol),
			graphNode("route:r", intelligence.NodeRoute),
			graphNode("message:m", intelligence.NodeMessage),
			graphNode("handler:h", intelligence.NodeHandler),
			graphNode("test:p.TestP", intelligence.NodeTest),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:p", intelligence.EdgeDeclares, "symbol:s", "p declares s"),
			graphEdge("package:p", intelligence.EdgeDeclares, "route:r", "p declares r"),
			graphEdge("package:p", intelligence.EdgeDeclares, "test:p.TestP", "p declares TestP"),
			graphEdge("handler:h", intelligence.EdgeHandles, "message:m", "h handles m"),
		},
	}
	snapshot := buildSnapshot(t, graph, intelligence.SnapshotMetadata{})
	coverage := query.Coverage{Complete: false, Reasons: []string{"package x did not load", "http edges missing"}}
	index := mustIndex(t, snapshot, coverage)
	coverage.Reasons[0] = "changed"

	check := func(label string, got query.Page) {
		t.Helper()
		checkCoverage(t, label, got.Coverage, query.Coverage{
			Complete: false,
			Reasons:  []string{"package x did not load", "http edges missing"},
		})
	}

	overview, err := index.Overview(query.Options{})
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	check("Overview", overview.Page)
	overview.Coverage.Reasons[0] = "caller mutation"

	deps, err := index.Dependencies("package:p", query.Forward, query.Options{Depth: 1})
	if err != nil {
		t.Fatalf("Dependencies: %v", err)
	}
	check("Dependencies", deps.Page)
	deps.Coverage.Reasons[0] = "caller mutation"

	trace, err := index.RouteTrace("route:r", query.Options{})
	if err != nil {
		t.Fatalf("RouteTrace: %v", err)
	}
	checkCoverage(t, "RouteTrace", trace.Coverage, query.Coverage{Reasons: []string{
		"package x did not load",
		"http edges missing",
		"route:r has no handles edge, so its handler is unknown",
		"route:r has no authorizes edge, so its security is unknown",
	}})
	trace.Coverage.Reasons[0] = "caller mutation"

	topology, err := index.MessageTopology(query.Options{})
	if err != nil {
		t.Fatalf("MessageTopology: %v", err)
	}
	check("MessageTopology", topology.Page)
	topology.Coverage.Reasons[0] = "caller mutation"

	impact, err := index.Impact("symbol:s", query.Options{})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	check("Impact", impact.Page)
	impact.Coverage.Reasons[0] = "caller mutation"

	tests, err := index.AffectedTests("package:p", query.Options{})
	if err != nil {
		t.Fatalf("AffectedTests: %v", err)
	}
	check("AffectedTests", tests.Page)
	tests.Coverage.Reasons[0] = "caller mutation"

	next, err := index.Overview(query.Options{})
	if err != nil {
		t.Fatalf("Overview again: %v", err)
	}
	check("Overview again", next.Page)
}

func isBase64URL(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

func TestCursorBinding(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:p", intelligence.NodePackage),
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
			graphNode("symbol:c", intelligence.NodeSymbol),
			graphNode("route:r1", intelligence.NodeRoute),
			graphNode("route:r2", intelligence.NodeRoute),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:p", intelligence.EdgeReferences, "symbol:a", "p uses a"),
			graphEdge("package:p", intelligence.EdgeReferences, "symbol:b", "p uses b"),
			graphEdge("package:p", intelligence.EdgeReferences, "symbol:c", "p uses c"),
			graphEdge("package:p", intelligence.EdgeDeclares, "route:r1", "p declares r1"),
			graphEdge("route:r1", intelligence.EdgeReferences, "symbol:a", "r1 uses a"),
			graphEdge("route:r1", intelligence.EdgeReferences, "symbol:b", "r1 uses b"),
			graphEdge("package:p", intelligence.EdgeDeclares, "route:r2", "p declares r2"),
		},
	}
	snapshot := buildSnapshot(t, graph, intelligence.SnapshotMetadata{})
	coverage := query.Coverage{Complete: false, Reasons: []string{"gap"}}
	index := mustIndex(t, snapshot, coverage)
	opts := query.Options{Depth: 2, PageSize: 1}

	first, err := index.Dependencies("package:p", query.Forward, opts)
	if err != nil {
		t.Fatalf("Dependencies first page: %v", err)
	}
	if got := itemIDs(first.Items); !reflect.DeepEqual(got, []string{"route:r1"}) {
		t.Fatalf("first page items = %v, want [route:r1]", got)
	}
	cursor := first.NextCursor
	if cursor == "" {
		t.Fatal("first page NextCursor is empty")
	}
	if !isBase64URL(cursor) {
		t.Errorf("cursor %q is not base64url text", cursor)
	}
	if strings.Contains(cursor, "symbol:") || strings.Contains(cursor, "sha256:") || strings.Contains(cursor, "dependencies") {
		t.Errorf("cursor %q leaks visible binding text", cursor)
	}

	withCursor := query.Options{Depth: 2, PageSize: 1, Cursor: cursor}
	second, err := index.Dependencies("package:p", query.Forward, withCursor)
	if err != nil {
		t.Fatalf("Dependencies second page: %v", err)
	}
	if got := itemIDs(second.Items); !reflect.DeepEqual(got, []string{"route:r2"}) {
		t.Fatalf("second page items = %v, want [route:r2]", got)
	}

	t.Run("wrong args", func(t *testing.T) {
		if _, err := index.Dependencies("symbol:a", query.Forward, withCursor); err == nil {
			t.Fatal("Dependencies accepted a cursor for another node")
		}
		if _, err := index.Dependencies("package:p", query.Reverse, withCursor); err == nil {
			t.Fatal("Dependencies accepted a cursor for another direction")
		}
	})

	t.Run("wrong depth", func(t *testing.T) {
		for _, depth := range []int{0, 1, 3, query.MaxDepth} {
			bad := withCursor
			bad.Depth = depth
			if _, err := index.Dependencies("package:p", query.Forward, bad); err == nil {
				t.Fatalf("Dependencies accepted a cursor with depth %d", depth)
			}
		}
	})

	t.Run("wrong page size", func(t *testing.T) {
		for _, pageSize := range []int{0, 2, query.MaxPageSize} {
			bad := withCursor
			bad.PageSize = pageSize
			if _, err := index.Dependencies("package:p", query.Forward, bad); err == nil {
				t.Fatalf("Dependencies accepted a cursor with page size %d", pageSize)
			}
		}
	})

	t.Run("wrong coverage", func(t *testing.T) {
		otherReasons := mustIndex(t, snapshot, query.Coverage{Complete: false, Reasons: []string{"different gap"}})
		if _, err := otherReasons.Dependencies("package:p", query.Forward, withCursor); err == nil {
			t.Fatal("Dependencies accepted a cursor for different coverage reasons")
		}
		complete := mustIndex(t, snapshot, query.Coverage{Complete: true, Reasons: []string{"gap"}})
		if _, err := complete.Dependencies("package:p", query.Forward, withCursor); err == nil {
			t.Fatal("Dependencies accepted a cursor for different coverage completeness")
		}
	})

	t.Run("wrong snapshot", func(t *testing.T) {
		otherSnapshot := buildSnapshot(t, graph, intelligence.SnapshotMetadata{GOOS: "plan9", GOARCH: "amd64"})
		if otherSnapshot.Hash == snapshot.Hash {
			t.Fatal("test snapshots unexpectedly share a hash")
		}
		otherIndex := mustIndex(t, otherSnapshot, coverage)
		if _, err := otherIndex.Dependencies("package:p", query.Forward, withCursor); err == nil {
			t.Fatal("Dependencies accepted a cursor for another snapshot")
		}
	})

	t.Run("wrong query", func(t *testing.T) {
		if _, err := index.Overview(withCursor); err == nil {
			t.Fatal("Overview accepted a Dependencies cursor")
		}
		if _, err := index.MessageTopology(withCursor); err == nil {
			t.Fatal("MessageTopology accepted a Dependencies cursor")
		}
		if _, err := index.RouteTrace("route:r1", withCursor); err == nil {
			t.Fatal("RouteTrace accepted a Dependencies cursor")
		}
		if _, err := index.Impact("package:p", withCursor); err == nil {
			t.Fatal("Impact accepted a Dependencies cursor")
		}
		if _, err := index.AffectedTests("package:p", withCursor); err == nil {
			t.Fatal("AffectedTests accepted a Dependencies cursor")
		}
	})

	t.Run("route args", func(t *testing.T) {
		routeFirst, err := index.RouteTrace("route:r1", query.Options{Depth: 2, PageSize: 1})
		if err != nil {
			t.Fatalf("RouteTrace first page: %v", err)
		}
		if routeFirst.NextCursor == "" {
			t.Fatal("RouteTrace first page has no cursor")
		}
		if _, err := index.RouteTrace("route:r2", query.Options{Depth: 2, PageSize: 1, Cursor: routeFirst.NextCursor}); err == nil {
			t.Fatal("RouteTrace accepted a cursor for another route")
		}
	})

	t.Run("tampered", func(t *testing.T) {
		flipped := []byte(cursor)
		if flipped[len(flipped)/2] == 'A' {
			flipped[len(flipped)/2] = 'B'
		} else {
			flipped[len(flipped)/2] = 'A'
		}
		cases := []string{string(flipped), cursor + "A", "not-a-cursor", "!!!!"}
		for _, badCursor := range cases[1:] {
			bad := withCursor
			bad.Cursor = badCursor
			if _, err := index.Dependencies("package:p", query.Forward, bad); err == nil {
				t.Fatalf("Dependencies accepted tampered cursor %q", badCursor)
			}
		}
		if string(flipped) == cursor {
			t.Fatal("tamper fixture did not change the cursor")
		}
		bad := withCursor
		bad.Cursor = string(flipped)
		if _, err := index.Dependencies("package:p", query.Forward, bad); err == nil {
			t.Fatal("Dependencies accepted a tampered cursor")
		}
	})

	t.Run("empty cursor starts first page", func(t *testing.T) {
		again, err := index.Dependencies("package:p", query.Forward, query.Options{Depth: 2, PageSize: 1})
		if err != nil {
			t.Fatalf("Dependencies: %v", err)
		}
		if got := itemIDs(again.Items); !reflect.DeepEqual(got, []string{"route:r1"}) {
			t.Fatalf("items = %v, want [route:r1]", got)
		}
	})
}

func TestConcurrentQueriesAndSnapshotIsolation(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:p", intelligence.NodePackage),
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
			graphNode("route:r", intelligence.NodeRoute),
			graphNode("message:m", intelligence.NodeMessage),
			graphNode("handler:h", intelligence.NodeHandler),
			graphNode("test:p.TestP", intelligence.NodeTest),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:p", intelligence.EdgeDeclares, "symbol:a", "p declares a"),
			graphEdge("package:p", intelligence.EdgeDeclares, "symbol:b", "p declares b"),
			graphEdge("package:p", intelligence.EdgeDeclares, "route:r", "p declares r"),
			graphEdge("package:p", intelligence.EdgeDeclares, "test:p.TestP", "p declares TestP"),
			graphEdge("route:r", intelligence.EdgeInjects, "symbol:a", "r injects a"),
			graphEdge("handler:h", intelligence.EdgeHandles, "message:m", "h handles m"),
		},
	}
	snapshot := buildSnapshot(t, graph, intelligence.SnapshotMetadata{})
	before := snapshot
	before.Graph.Nodes = append([]intelligence.Node(nil), snapshot.Graph.Nodes...)
	before.Graph.Edges = append([]intelligence.Edge(nil), snapshot.Graph.Edges...)
	coverage := query.Coverage{Complete: false, Reasons: []string{"gap"}}
	index := mustIndex(t, snapshot, coverage)

	if !reflect.DeepEqual(snapshot, before) {
		t.Fatal("New mutated the input snapshot")
	}

	result, err := index.Dependencies("package:p", query.Forward, query.Options{Depth: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("Dependencies: %v", err)
	}
	if len(result.Items) == 0 || result.Items[0].Edge == nil {
		t.Fatalf("Dependencies returned no edged items: %+v", result)
	}
	originalEdge := *result.Items[0].Edge
	originalName := result.Items[0].Node.Name
	result.Items[0].Edge.Evidence = "mutated by caller"
	result.Items[0].Node.Name = "mutated by caller"
	result.Items[0].Edge.Kind = intelligence.EdgeAccepts

	again, err := index.Dependencies("package:p", query.Forward, query.Options{Depth: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("Dependencies again: %v", err)
	}
	if again.Items[0].Node.Name != originalName {
		t.Errorf("caller mutation changed indexed node Name to %q", again.Items[0].Node.Name)
	}
	if again.Items[0].Edge == nil || !reflect.DeepEqual(*again.Items[0].Edge, originalEdge) {
		t.Errorf("caller mutation changed indexed edge to %+v, want %+v", again.Items[0].Edge, originalEdge)
	}

	// Mutating the snapshot slices after New must not change the index.
	for i := range snapshot.Graph.Nodes {
		snapshot.Graph.Nodes[i].Name = "external mutation"
	}
	for i := range snapshot.Graph.Edges {
		snapshot.Graph.Edges[i].Evidence = "external mutation"
	}
	isolated, err := index.Dependencies("package:p", query.Forward, query.Options{Depth: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("Dependencies after external mutation: %v", err)
	}
	if isolated.Items[0].Node.Name == "external mutation" {
		t.Error("index shares node storage with the input snapshot")
	}
	if isolated.Items[0].Edge == nil || isolated.Items[0].Edge.Evidence == "external mutation" {
		t.Error("index shares edge storage with the input snapshot")
	}

	// Query concurrently; the race detector checks that the index is read-only.
	index = mustIndex(t, before, coverage)
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for range 8 {
		wg.Go(func() {
			for range 10 {
				overview, overviewErr := index.Overview(query.Options{PageSize: 2})
				if overviewErr != nil {
					errs <- overviewErr
					return
				}
				if len(overview.Packages) == 0 {
					errs <- errNoPackages
					return
				}
				if _, callErr := index.Dependencies("package:p", query.Forward, query.Options{}); callErr != nil {
					errs <- callErr
					return
				}
				if _, callErr := index.RouteTrace("route:r", query.Options{}); callErr != nil {
					errs <- callErr
					return
				}
				if _, callErr := index.MessageTopology(query.Options{}); callErr != nil {
					errs <- callErr
					return
				}
				if _, callErr := index.Impact("symbol:a", query.Options{}); callErr != nil {
					errs <- callErr
					return
				}
				tests, testsErr := index.AffectedTests("package:p", query.Options{})
				if testsErr != nil {
					errs <- testsErr
					return
				}
				if len(tests.Tests) == 0 {
					errs <- errNoTests
					return
				}
				tests.Tests[0].Node.Name = "local mutation"
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent query: %v", err)
	}
}

var (
	errNoPackages = queryError("no packages")
	errNoTests    = queryError("no tests")
)

type queryError string

func (e queryError) Error() string { return string(e) }
