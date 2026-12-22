package query_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
)

func TestPaginationOrderAndTieBreak(t *testing.T) {
	rootEdgeA := graphEdge("package:root", intelligence.EdgeReferences, "symbol:a", "root uses a")
	rootEdgeB := graphEdge("package:root", intelligence.EdgeReferences, "symbol:b", "root uses b")
	edgeAT1 := graphEdge("symbol:a", intelligence.EdgeReferences, "symbol:t1", "a uses t1")
	edgeBT1 := graphEdge("symbol:b", intelligence.EdgeDeclares, "symbol:t1", "b declares t1")
	edgeAT2 := graphEdge("symbol:a", intelligence.EdgeDeclares, "symbol:t2", "a declares t2")
	edgeBT2 := graphEdge("symbol:b", intelligence.EdgeDeclares, "symbol:t2", "b declares t2")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:root", intelligence.NodePackage),
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
			graphNode("symbol:t1", intelligence.NodeSymbol),
			graphNode("symbol:t2", intelligence.NodeSymbol),
		},
		Edges: []intelligence.Edge{rootEdgeA, rootEdgeB, edgeAT1, edgeBT1, edgeAT2, edgeBT2},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})
	opts := query.Options{Depth: 2, PageSize: 2}

	first, err := index.Dependencies("package:root", query.Forward, opts)
	if err != nil {
		t.Fatalf("Dependencies first page: %v", err)
	}
	if got := itemIDs(first.Items); !reflect.DeepEqual(got, []string{"symbol:a", "symbol:b"}) {
		t.Fatalf("first page items = %v, want [symbol:a symbol:b]", got)
	}
	if first.NextCursor == "" {
		t.Fatal("first page NextCursor is empty")
	}
	if !first.TruncatedBySize || !first.Truncated || first.TruncatedByDepth {
		t.Errorf("first page flags: TruncatedBySize=%v Truncated=%v TruncatedByDepth=%v, want true true false",
			first.TruncatedBySize, first.Truncated, first.TruncatedByDepth)
	}
	if first.Items[0].Distance != 1 || first.Items[1].Distance != 1 {
		t.Errorf("first page distances = %d,%d, want 1,1", first.Items[0].Distance, first.Items[1].Distance)
	}
	checkItemEdge(t, first.Items[0], &rootEdgeA)
	checkItemEdge(t, first.Items[1], &rootEdgeB)

	second, err := index.Dependencies("package:root", query.Forward, query.Options{Depth: 2, PageSize: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("Dependencies second page: %v", err)
	}
	if got := itemIDs(second.Items); !reflect.DeepEqual(got, []string{"symbol:t1", "symbol:t2"}) {
		t.Fatalf("second page items = %v, want [symbol:t1 symbol:t2]", got)
	}
	if second.NextCursor != "" {
		t.Errorf("second page NextCursor = %q, want empty", second.NextCursor)
	}
	if second.Truncated || second.TruncatedBySize || second.TruncatedByDepth {
		t.Errorf("second page flags: Truncated=%v TruncatedBySize=%v TruncatedByDepth=%v, want false",
			second.Truncated, second.TruncatedBySize, second.TruncatedByDepth)
	}
	if second.Items[0].Distance != 2 || second.Items[1].Distance != 2 {
		t.Errorf("second page distances = %d,%d, want 2,2", second.Items[0].Distance, second.Items[1].Distance)
	}
	// t1 can be reached from a by references or b by declares; declares sorts first.
	checkItemEdge(t, second.Items[0], &edgeBT1)
	// t2 is reached from a and b by declares; from a sorts first.
	checkItemEdge(t, second.Items[1], &edgeAT2)
}

func TestCyclesTerminate(t *testing.T) {
	edgeAB := graphEdge("symbol:a", intelligence.EdgeReferences, "symbol:b", "a to b")
	edgeBC := graphEdge("symbol:b", intelligence.EdgeReferences, "symbol:c", "b to c")
	edgeCA := graphEdge("symbol:c", intelligence.EdgeReferences, "symbol:a", "c to a")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
			graphNode("symbol:c", intelligence.NodeSymbol),
		},
		Edges: []intelligence.Edge{edgeAB, edgeBC, edgeCA},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})

	forward, err := index.Dependencies("symbol:a", query.Forward, query.Options{Depth: 10, PageSize: 10})
	if err != nil {
		t.Fatalf("Dependencies forward: %v", err)
	}
	if got := itemIDs(forward.Items); !reflect.DeepEqual(got, []string{"symbol:b", "symbol:c"}) {
		t.Fatalf("forward items = %v, want [symbol:b symbol:c]", got)
	}
	if forward.Truncated || forward.TruncatedByDepth || forward.TruncatedBySize {
		t.Errorf("forward flags = %+v, want none", forward.Page)
	}
	checkItemEdge(t, forward.Items[0], &edgeAB)
	checkItemEdge(t, forward.Items[1], &edgeBC)

	reverse, err := index.Dependencies("symbol:a", query.Reverse, query.Options{Depth: 10, PageSize: 10})
	if err != nil {
		t.Fatalf("Dependencies reverse: %v", err)
	}
	if got := itemIDs(reverse.Items); !reflect.DeepEqual(got, []string{"symbol:c", "symbol:b"}) {
		t.Fatalf("reverse items = %v, want [symbol:c symbol:b]", got)
	}
	checkItemEdge(t, reverse.Items[0], &edgeCA)
	checkItemEdge(t, reverse.Items[1], &edgeBC)

	impact, err := index.Impact("symbol:a", query.Options{Depth: 10, PageSize: 10})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if got := itemIDs(impact.Items); !reflect.DeepEqual(got, []string{"symbol:c", "symbol:b"}) {
		t.Fatalf("impact items = %v, want [symbol:c symbol:b]", got)
	}
	if impact.Truncated {
		t.Errorf("impact Truncated = true on a terminated cycle")
	}

	twoCycle := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
		},
		Edges: []intelligence.Edge{
			graphEdge("symbol:a", intelligence.EdgeReferences, "symbol:b", "a to b"),
			graphEdge("symbol:b", intelligence.EdgeReferences, "symbol:a", "b to a"),
		},
	}
	twoIndex := mustIndex(t, buildSnapshot(t, twoCycle, intelligence.SnapshotMetadata{}), query.Coverage{})
	bound, err := twoIndex.Dependencies("symbol:a", query.Forward, query.Options{Depth: 1})
	if err != nil {
		t.Fatalf("Dependencies bound: %v", err)
	}
	if got := itemIDs(bound.Items); !reflect.DeepEqual(got, []string{"symbol:b"}) {
		t.Fatalf("bound items = %v, want [symbol:b]", got)
	}
	if bound.TruncatedByDepth || bound.Truncated {
		t.Errorf("edge back to a visited node marked depth truncation: %+v", bound.Page)
	}
}

func TestTruncationByDepth(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("symbol:p0", intelligence.NodeSymbol),
			graphNode("symbol:p1", intelligence.NodeSymbol),
			graphNode("symbol:p2", intelligence.NodeSymbol),
			graphNode("symbol:p3", intelligence.NodeSymbol),
			graphNode("symbol:p4", intelligence.NodeSymbol),
			graphNode("symbol:p5", intelligence.NodeSymbol),
		},
	}
	for i := range 5 {
		graph.Edges = append(graph.Edges, graphEdge(
			fmt.Sprintf("symbol:p%d", i),
			intelligence.EdgeReferences,
			fmt.Sprintf("symbol:p%d", i+1),
			fmt.Sprintf("p%d uses p%d", i, i+1),
		))
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})

	t.Run("depth cuts the chain", func(t *testing.T) {
		result, err := index.Dependencies("symbol:p0", query.Forward, query.Options{Depth: 2})
		if err != nil {
			t.Fatalf("Dependencies: %v", err)
		}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, []string{"symbol:p1", "symbol:p2"}) {
			t.Fatalf("items = %v, want [symbol:p1 symbol:p2]", got)
		}
		if !result.TruncatedByDepth || !result.Truncated {
			t.Errorf("TruncatedByDepth = %v, Truncated = %v, want true", result.TruncatedByDepth, result.Truncated)
		}
		if result.TruncatedBySize {
			t.Errorf("TruncatedBySize = true, want false")
		}
		if result.NextCursor != "" {
			t.Errorf("NextCursor = %q, want empty", result.NextCursor)
		}
	})

	t.Run("depth covers full chain", func(t *testing.T) {
		result, err := index.Dependencies("symbol:p0", query.Forward, query.Options{Depth: 5})
		if err != nil {
			t.Fatalf("Dependencies: %v", err)
		}
		if got := len(result.Items); got != 5 {
			t.Fatalf("got %d items, want 5", got)
		}
		if result.Truncated || result.TruncatedByDepth || result.TruncatedBySize {
			t.Errorf("flags = %+v, want none", result.Page)
		}
	})

	t.Run("depth flag repeats across pages", func(t *testing.T) {
		first, err := index.Dependencies("symbol:p0", query.Forward, query.Options{Depth: 2, PageSize: 1})
		if err != nil {
			t.Fatalf("first page: %v", err)
		}
		if got := itemIDs(first.Items); !reflect.DeepEqual(got, []string{"symbol:p1"}) {
			t.Fatalf("first page items = %v, want [symbol:p1]", got)
		}
		if !first.TruncatedByDepth || !first.TruncatedBySize || !first.Truncated {
			t.Errorf("first page flags = %+v, want all truncation flags", first.Page)
		}
		if first.NextCursor == "" {
			t.Fatal("first page NextCursor is empty")
		}
		second, err := index.Dependencies("symbol:p0", query.Forward, query.Options{Depth: 2, PageSize: 1, Cursor: first.NextCursor})
		if err != nil {
			t.Fatalf("second page: %v", err)
		}
		if got := itemIDs(second.Items); !reflect.DeepEqual(got, []string{"symbol:p2"}) {
			t.Fatalf("second page items = %v, want [symbol:p2]", got)
		}
		if second.NextCursor != "" || second.TruncatedBySize {
			t.Errorf("last page NextCursor=%q TruncatedBySize=%v, want empty false", second.NextCursor, second.TruncatedBySize)
		}
		if !second.TruncatedByDepth || !second.Truncated {
			t.Errorf("last page TruncatedByDepth=%v Truncated=%v, want true", second.TruncatedByDepth, second.Truncated)
		}
	})
}

func TestVisitCapTruncation(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{graphNode("route:root", intelligence.NodeRoute)},
	}
	for i := 0; i <= query.MaxVisited; i++ {
		id := fmt.Sprintf("symbol:n%05d", i)
		graph.Nodes = append(graph.Nodes, graphNode(id, intelligence.NodeSymbol))
		graph.Edges = append(graph.Edges, graphEdge("route:root", intelligence.EdgeReferences, id, "root uses "+id))
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})
	opts := query.Options{Depth: 1, PageSize: query.MaxPageSize}

	t.Run("dependencies stops at MaxVisited", func(t *testing.T) {
		page, err := index.Dependencies("route:root", query.Forward, opts)
		if err != nil {
			t.Fatalf("first page: %v", err)
		}
		total := len(page.Items)
		if total != query.MaxPageSize {
			t.Fatalf("first page has %d items, want %d", total, query.MaxPageSize)
		}
		if page.NextCursor == "" || !page.TruncatedBySize || !page.Truncated {
			t.Errorf("first page NextCursor=%q TruncatedBySize=%v Truncated=%v, want cursor and true flags",
				page.NextCursor, page.TruncatedBySize, page.Truncated)
		}
		last := page
		for last.NextCursor != "" {
			next, err := index.Dependencies("route:root", query.Forward, query.Options{Depth: 1, PageSize: query.MaxPageSize, Cursor: last.NextCursor})
			if err != nil {
				t.Fatalf("next page: %v", err)
			}
			total += len(next.Items)
			last = next
		}
		// The start node counts toward MaxVisited and is excluded from the items.
		if want := query.MaxVisited - 1; total != want {
			t.Errorf("total items = %d, want %d", total, want)
		}
		if !last.TruncatedBySize || !last.Truncated {
			t.Errorf("last page TruncatedBySize=%v Truncated=%v, want true because the visit cap was reached",
				last.TruncatedBySize, last.Truncated)
		}
		if last.TruncatedByDepth {
			t.Errorf("last page TruncatedByDepth = true, want false")
		}
		if len(last.Items) == 0 {
			t.Fatal("last page is empty")
		}
		if got, want := last.Items[len(last.Items)-1].Node.ID, fmt.Sprintf("symbol:n%05d", query.MaxVisited-2); got != want {
			t.Errorf("last item ID = %q, want %q", got, want)
		}
	})

	t.Run("route trace keeps the root inside the cap", func(t *testing.T) {
		first, err := index.RouteTrace("route:root", opts)
		if err != nil {
			t.Fatalf("first page: %v", err)
		}
		if len(first.Items) != query.MaxPageSize {
			t.Fatalf("first page has %d items, want %d", len(first.Items), query.MaxPageSize)
		}
		if first.Items[0].Node.ID != "route:root" || first.Items[0].Distance != 0 || first.Items[0].Edge != nil {
			t.Errorf("first item = %+v, want route root at distance 0 with nil edge", first.Items[0])
		}
		total := len(first.Items)
		last := first
		for last.NextCursor != "" {
			next, err := index.RouteTrace("route:root", query.Options{Depth: 1, PageSize: query.MaxPageSize, Cursor: last.NextCursor})
			if err != nil {
				t.Fatalf("next page: %v", err)
			}
			total += len(next.Items)
			last = next
		}
		if want := query.MaxVisited; total != want {
			t.Errorf("total items = %d, want %d", total, want)
		}
		if !last.TruncatedBySize || !last.Truncated {
			t.Errorf("last page TruncatedBySize=%v Truncated=%v, want true", last.TruncatedBySize, last.Truncated)
		}
	})
}

func TestUnknownNodeAndEmptyResults(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("symbol:lonely", intelligence.NodeSymbol),
			graphNode("route:empty", intelligence.NodeRoute),
			graphNode("package:empty", intelligence.NodePackage),
		},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: false, Reasons: []string{"gap"}})

	if _, err := index.Dependencies("symbol:missing", query.Forward, query.Options{}); err == nil {
		t.Error("Dependencies accepted an unknown node ID")
	}
	if _, err := index.Impact("symbol:missing", query.Options{}); err == nil {
		t.Error("Impact accepted an unknown node ID")
	}
	if _, err := index.AffectedTests("symbol:missing", query.Options{}); err == nil {
		t.Error("AffectedTests accepted an unknown node ID")
	}
	if _, err := index.RouteTrace("route:missing", query.Options{}); err == nil {
		t.Error("RouteTrace accepted an unknown node ID")
	}
	if _, err := index.RouteTrace("symbol:lonely", query.Options{}); err == nil {
		t.Error("RouteTrace accepted a non-route node")
	}
	if _, err := index.RouteTrace("package:empty", query.Options{}); err == nil {
		t.Error("RouteTrace accepted a package node")
	}

	deps, err := index.Dependencies("symbol:lonely", query.Forward, query.Options{})
	if err != nil {
		t.Fatalf("Dependencies isolated node: %v", err)
	}
	if len(deps.Items) != 0 || deps.Truncated || deps.NextCursor != "" {
		t.Errorf("Dependencies isolated = %+v, want empty untruncated result", deps)
	}
	impact, err := index.Impact("symbol:lonely", query.Options{})
	if err != nil {
		t.Fatalf("Impact isolated node: %v", err)
	}
	if len(impact.Items) != 0 || impact.Truncated || impact.NextCursor != "" {
		t.Errorf("Impact isolated = %+v, want empty untruncated result", impact)
	}
	tests, err := index.AffectedTests("package:empty", query.Options{})
	if err != nil {
		t.Fatalf("AffectedTests empty package: %v", err)
	}
	if len(tests.Tests) != 0 || tests.Selection != query.SelectionCandidate {
		t.Errorf("AffectedTests empty = selection %q tests %v, want candidate and no tests", tests.Selection, itemIDs(tests.Tests))
	}
	trace, err := index.RouteTrace("route:empty", query.Options{})
	if err != nil {
		t.Fatalf("RouteTrace empty route: %v", err)
	}
	if len(trace.Items) != 1 || trace.Items[0].Node.ID != "route:empty" || trace.Items[0].Distance != 0 || trace.Items[0].Edge != nil {
		t.Errorf("RouteTrace empty route = %+v, want only the root item at distance 0 with nil edge", trace.Items)
	}
	checkCoverage(t, "RouteTrace empty", trace.Coverage, query.Coverage{Complete: false, Reasons: []string{
		"gap",
		"route:empty has no handles edge, so its handler is unknown",
		"route:empty has no authorizes edge, so its security is unknown",
	}})

	emptyGraph := intelligence.Graph{}
	emptyIndex := mustIndex(t, buildSnapshot(t, emptyGraph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})
	overview, err := emptyIndex.Overview(query.Options{})
	if err != nil {
		t.Fatalf("Overview empty graph: %v", err)
	}
	if len(overview.NodeCounts) != 0 || len(overview.EdgeCounts) != 0 || len(overview.Packages) != 0 {
		t.Errorf("Overview empty graph = %+v, want no counts or packages", overview)
	}
	if overview.Truncated || overview.NextCursor != "" {
		t.Errorf("Overview empty graph truncated flags = %+v", overview.Page)
	}
}

func TestOverviewCountsAndPackages(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:p1", intelligence.NodePackage),
			graphNode("package:p2", intelligence.NodePackage),
			graphNode("package:p3", intelligence.NodePackage),
			graphNode("symbol:s1", intelligence.NodeSymbol),
			graphNode("symbol:s2", intelligence.NodeSymbol),
			graphNode("route:r", intelligence.NodeRoute),
			graphNode("config-key:k", intelligence.NodeConfigKey),
			graphNode("test:p1.TestA", intelligence.NodeTest),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:p1", intelligence.EdgeDeclares, "symbol:s1", "p1 declares s1"),
			graphEdge("package:p1", intelligence.EdgeDeclares, "symbol:s2", "p1 declares s2"),
			graphEdge("package:p2", intelligence.EdgeImports, "package:p1", "p2 imports p1"),
			graphEdge("route:r", intelligence.EdgeReferences, "symbol:s1", "r references s1"),
			graphEdge("symbol:s1", intelligence.EdgeReferences, "config-key:k", "s1 reads k"),
			graphEdge("package:p1", intelligence.EdgeDeclares, "test:p1.TestA", "p1 declares TestA"),
		},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})
	opts := query.Options{PageSize: 2}

	first, err := index.Overview(opts)
	if err != nil {
		t.Fatalf("Overview first page: %v", err)
	}
	wantNodes := []query.NodeKindCount{
		{Kind: intelligence.NodeConfigKey, Count: 1},
		{Kind: intelligence.NodePackage, Count: 3},
		{Kind: intelligence.NodeRoute, Count: 1},
		{Kind: intelligence.NodeSymbol, Count: 2},
		{Kind: intelligence.NodeTest, Count: 1},
	}
	if !reflect.DeepEqual(first.NodeCounts, wantNodes) {
		t.Errorf("NodeCounts = %+v, want %+v", first.NodeCounts, wantNodes)
	}
	wantEdges := []query.EdgeKindCount{
		{Kind: intelligence.EdgeDeclares, Count: 3},
		{Kind: intelligence.EdgeImports, Count: 1},
		{Kind: intelligence.EdgeReferences, Count: 2},
	}
	if !reflect.DeepEqual(first.EdgeCounts, wantEdges) {
		t.Errorf("EdgeCounts = %+v, want %+v", first.EdgeCounts, wantEdges)
	}
	if got, want := first.Packages, []string{"package:p1", "package:p2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("first Packages = %v, want %v", got, want)
	}
	if first.NextCursor == "" {
		t.Fatal("first page NextCursor is empty")
	}
	if !first.TruncatedBySize || !first.Truncated || first.TruncatedByDepth {
		t.Errorf("first page flags = %+v, want TruncatedBySize and Truncated only", first.Page)
	}

	second, err := index.Overview(query.Options{PageSize: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("Overview second page: %v", err)
	}
	if got, want := second.Packages, []string{"package:p3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("second Packages = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(second.NodeCounts, wantNodes) {
		t.Errorf("second NodeCounts = %+v, want complete counts %+v", second.NodeCounts, wantNodes)
	}
	if !reflect.DeepEqual(second.EdgeCounts, wantEdges) {
		t.Errorf("second EdgeCounts = %+v, want complete counts %+v", second.EdgeCounts, wantEdges)
	}
	if second.NextCursor != "" || second.Truncated || second.TruncatedBySize {
		t.Errorf("second page = %+v, want no cursor and no truncation", second.Page)
	}
}

func TestDependenciesForwardAndReverse(t *testing.T) {
	edgeAB := graphEdge("symbol:a", intelligence.EdgeReferences, "symbol:b", "a uses b")
	edgeCA := graphEdge("symbol:c", intelligence.EdgeImports, "symbol:a", "c imports a")
	edgeBD := graphEdge("symbol:b", intelligence.EdgeReferences, "symbol:d", "b uses d")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("symbol:a", intelligence.NodeSymbol),
			graphNode("symbol:b", intelligence.NodeSymbol),
			graphNode("symbol:c", intelligence.NodeSymbol),
			graphNode("symbol:d", intelligence.NodeSymbol),
		},
		Edges: []intelligence.Edge{edgeAB, edgeCA, edgeBD},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})

	forward, err := index.Dependencies("symbol:a", query.Forward, query.Options{Depth: 2})
	if err != nil {
		t.Fatalf("Dependencies forward: %v", err)
	}
	if got, want := itemIDs(forward.Items), []string{"symbol:b", "symbol:d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("forward items = %v, want %v", got, want)
	}
	if forward.Items[0].Distance != 1 || forward.Items[1].Distance != 2 {
		t.Errorf("forward distances = %d,%d, want 1,2", forward.Items[0].Distance, forward.Items[1].Distance)
	}
	checkItemEdge(t, forward.Items[0], &edgeAB)
	checkItemEdge(t, forward.Items[1], &edgeBD)

	reverse, err := index.Dependencies("symbol:a", query.Reverse, query.Options{Depth: 2})
	if err != nil {
		t.Fatalf("Dependencies reverse: %v", err)
	}
	if got, want := itemIDs(reverse.Items), []string{"symbol:c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("reverse items = %v, want %v", got, want)
	}
	if reverse.Items[0].Distance != 1 {
		t.Errorf("reverse distance = %d, want 1", reverse.Items[0].Distance)
	}
	checkItemEdge(t, reverse.Items[0], &edgeCA)

	reverseB, err := index.Dependencies("symbol:b", query.Reverse, query.Options{Depth: 2})
	if err != nil {
		t.Fatalf("Dependencies reverse from b: %v", err)
	}
	if got, want := itemIDs(reverseB.Items), []string{"symbol:a", "symbol:c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("reverse from b items = %v, want %v", got, want)
	}
	checkItemEdge(t, reverseB.Items[0], &edgeAB)
	checkItemEdge(t, reverseB.Items[1], &edgeCA)
}

func TestRouteTraceThinRouteReportsCoverageGap(t *testing.T) {
	routeEdge := graphEdge("package:example.com/app/internal/http", intelligence.EdgeDeclares, "route:users.list", "internal/http/routes.go:10 declares route:users.list")
	handlerEdge := graphEdge("package:example.com/app/internal/http", intelligence.EdgeDeclares, "symbol:example.com/app/internal/http.ListUsers", "internal/http/handler.go:12 declares ListUsers")
	importEdge := graphEdge("package:example.com/app/internal/http", intelligence.EdgeImports, "package:example.com/app/internal/app", "internal/http/handler.go:4 imports app")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("route:users.list", intelligence.NodeRoute),
			graphNode("package:example.com/app/internal/http", intelligence.NodePackage),
			graphNode("symbol:example.com/app/internal/http.ListUsers", intelligence.NodeSymbol),
			graphNode("package:example.com/app/internal/app", intelligence.NodePackage),
		},
		Edges: []intelligence.Edge{routeEdge, handlerEdge, importEdge},
	}
	snapshot := buildSnapshot(t, graph, intelligence.SnapshotMetadata{})
	index := mustIndex(t, snapshot, query.Coverage{Complete: true})

	trace, err := index.RouteTrace("route:users.list", query.Options{})
	if err != nil {
		t.Fatalf("RouteTrace: %v", err)
	}
	wantIDs := []string{
		"route:users.list",
		"package:example.com/app/internal/http",
	}
	if got := itemIDs(trace.Items); !reflect.DeepEqual(got, wantIDs) {
		t.Fatalf("trace items = %v, want %v", got, wantIDs)
	}
	root := trace.Items[0]
	if root.Distance != 0 {
		t.Errorf("root distance = %d, want 0", root.Distance)
	}
	checkItemEdge(t, root, nil)

	pkg := trace.Items[1]
	if pkg.Distance != 1 {
		t.Errorf("package distance = %d, want 1", pkg.Distance)
	}
	checkItemEdge(t, pkg, &routeEdge)

	if trace.Truncated || trace.TruncatedByDepth || trace.TruncatedBySize {
		t.Errorf("trace flags = %+v, want none", trace.Page)
	}
	checkCoverage(t, "RouteTrace gap", trace.Coverage, query.Coverage{Reasons: []string{
		"route:users.list has no handles edge, so its handler is unknown",
		"route:users.list has no authorizes edge, so its security is unknown",
	}})

	if _, err := index.RouteTrace("package:example.com/app/internal/http", query.Options{}); err == nil {
		t.Fatal("RouteTrace accepted a non-route node")
	}
}

// TestRouteTraceDeclaredNoPermissionIsKnown checks that a route with a handles
// edge and no authorizes edge has no declared permission, known rather than
// missing data.
func TestRouteTraceDeclaredNoPermissionIsKnown(t *testing.T) {
	handles := graphEdge("route:users.list", intelligence.EdgeHandles, "handler:users.list", "internal/http/routes.go:10 registers users.list")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("route:users.list", intelligence.NodeRoute),
			graphNode("handler:users.list", intelligence.NodeHandler),
		},
		Edges: []intelligence.Edge{handles},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})
	trace, err := index.RouteTrace("route:users.list", query.Options{})
	if err != nil {
		t.Fatalf("RouteTrace: %v", err)
	}
	want := []string{"route:users.list", "handler:users.list"}
	if got := itemIDs(trace.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("trace items = %v, want %v", got, want)
	}
	checkCoverage(t, "declared no permission", trace.Coverage, query.Coverage{Complete: true})
}

func TestRouteTraceExcludesSiblingRoutes(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:web", intelligence.NodePackage),
			graphNode("route:one", intelligence.NodeRoute),
			graphNode("route:two", intelligence.NodeRoute),
			graphNode("handler:one", intelligence.NodeHandler),
			graphNode("handler:two", intelligence.NodeHandler),
			graphNode("service:users", intelligence.NodeService),
			graphNode("permission:admin", intelligence.NodePermission),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:web", intelligence.EdgeDeclares, "route:one", "web/routes.go:1"),
			graphEdge("package:web", intelligence.EdgeDeclares, "route:two", "web/routes.go:2"),
			graphEdge("package:web", intelligence.EdgeDeclares, "handler:one", "web/routes.go:3"),
			graphEdge("handler:one", intelligence.EdgeHandles, "route:one", "web/routes.go:1"),
			graphEdge("route:two", intelligence.EdgeHandles, "handler:two", "web/routes.go:2"),
			graphEdge("handler:one", intelligence.EdgeInjects, "service:users", "web/routes.go:3"),
			graphEdge("permission:admin", intelligence.EdgeAuthorizes, "route:one", "web/routes.go:1"),
		},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})
	trace, err := index.RouteTrace("route:one", query.Options{Depth: 5})
	if err != nil {
		t.Fatalf("RouteTrace: %v", err)
	}
	want := []string{"route:one", "handler:one", "package:web", "permission:admin", "service:users"}
	if got := itemIDs(trace.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("trace = %v, want %v", got, want)
	}
	checkCoverage(t, "connected route", trace.Coverage, query.Coverage{Complete: true})
}
