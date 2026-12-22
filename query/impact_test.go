package query_test

import (
	"reflect"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
)

func TestImpactBindingAndConstructor(t *testing.T) {
	svcToCfg := graphEdge("service:app.UserService", intelligence.EdgeReferences, "config-key:db.host", "UserService reads db.host")
	bindingToSvc := graphEdge("binding:user", intelligence.EdgeBinds, "service:app.UserService", "binding selects UserService")
	ctorToSvc := graphEdge("constructor:app.NewUser", intelligence.EdgeReturns, "service:app.UserService", "NewUser returns UserService")
	handlerToSvc := graphEdge("handler:users", intelligence.EdgeInjects, "service:app.UserService", "users handler injects UserService")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("config-key:db.host", intelligence.NodeConfigKey),
			graphNode("service:app.UserService", intelligence.NodeService),
			graphNode("binding:user", intelligence.NodeBinding),
			graphNode("constructor:app.NewUser", intelligence.NodeConstructor),
			graphNode("handler:users", intelligence.NodeHandler),
		},
		Edges: []intelligence.Edge{svcToCfg, bindingToSvc, ctorToSvc, handlerToSvc},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})

	t.Run("incoming edge to a changed config key", func(t *testing.T) {
		result, err := index.Impact("config-key:db.host", query.Options{Depth: 2})
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		want := []string{"service:app.UserService", "binding:user", "constructor:app.NewUser", "handler:users"}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		if result.Items[0].Distance != 1 {
			t.Errorf("service distance = %d, want 1", result.Items[0].Distance)
		}
		checkItemEdge(t, result.Items[0], &svcToCfg)
		if result.Items[1].Distance != 2 || result.Items[2].Distance != 2 || result.Items[3].Distance != 2 {
			t.Errorf("dependent distances = %d,%d,%d, want 2,2,2",
				result.Items[1].Distance, result.Items[2].Distance, result.Items[3].Distance)
		}
		checkItemEdge(t, result.Items[1], &bindingToSvc)
		checkItemEdge(t, result.Items[2], &ctorToSvc)
		checkItemEdge(t, result.Items[3], &handlerToSvc)
		if result.Truncated {
			t.Errorf("Truncated = true, want false")
		}
	})

	t.Run("binding follows outgoing binds", func(t *testing.T) {
		result, err := index.Impact("binding:user", query.Options{Depth: 2})
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		want := []string{"service:app.UserService", "constructor:app.NewUser", "handler:users"}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		if result.Items[0].Distance != 1 {
			t.Errorf("service distance = %d, want 1", result.Items[0].Distance)
		}
		checkItemEdge(t, result.Items[0], &bindingToSvc)
		for _, item := range result.Items {
			if item.Node.ID == "binding:user" {
				t.Fatalf("Impact included the start node: %+v", item)
			}
		}

		shallow, err := index.Impact("binding:user", query.Options{Depth: 1})
		if err != nil {
			t.Fatalf("Impact depth 1: %v", err)
		}
		if got := itemIDs(shallow.Items); !reflect.DeepEqual(got, []string{"service:app.UserService"}) {
			t.Fatalf("depth 1 items = %v, want [service:app.UserService]", got)
		}
		if !shallow.TruncatedByDepth || !shallow.Truncated {
			t.Errorf("depth 1 flags = %+v, want TruncatedByDepth and Truncated", shallow.Page)
		}
	})

	t.Run("constructor follows outgoing returns", func(t *testing.T) {
		result, err := index.Impact("constructor:app.NewUser", query.Options{Depth: 2})
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		want := []string{"service:app.UserService", "binding:user", "handler:users"}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		if result.Items[0].Distance != 1 {
			t.Errorf("service distance = %d, want 1", result.Items[0].Distance)
		}
		checkItemEdge(t, result.Items[0], &ctorToSvc)
		checkItemEdge(t, result.Items[1], &bindingToSvc)
		checkItemEdge(t, result.Items[2], &handlerToSvc)
	})

	t.Run("service follows incoming edges", func(t *testing.T) {
		result, err := index.Impact("service:app.UserService", query.Options{Depth: 1})
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		want := []string{"binding:user", "constructor:app.NewUser", "handler:users"}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		checkItemEdge(t, result.Items[0], &bindingToSvc)
		checkItemEdge(t, result.Items[1], &ctorToSvc)
		checkItemEdge(t, result.Items[2], &handlerToSvc)
		if result.Truncated || result.TruncatedByDepth {
			t.Errorf("flags = %+v, want no depth truncation because every edge returns to visited nodes", result.Page)
		}
		for _, item := range result.Items {
			if item.Node.ID == "service:app.UserService" {
				t.Fatalf("Impact included the start node: %+v", item)
			}
		}
	})
}

func TestImpactPackageStartAndSymbolImporters(t *testing.T) {
	domainDeclaresSvc := graphEdge("package:domain", intelligence.EdgeDeclares, "symbol:domain.Svc", "domain/service.go:3 declares Svc")
	domainDeclaresOther := graphEdge("package:domain", intelligence.EdgeDeclares, "symbol:domain.Other", "domain/other.go:3 declares Other")
	domainDeclaresThing := graphEdge("package:domain", intelligence.EdgeDeclares, "type:domain.Thing", "domain/thing.go:3 declares Thing")
	appImportsDomain := graphEdge("package:app", intelligence.EdgeImports, "package:domain", "app/service.go:4 imports domain")
	appDeclaresService := graphEdge("package:app", intelligence.EdgeDeclares, "symbol:app.Service", "app/service.go:8 declares Service")
	httpImportsApp := graphEdge("package:http", intelligence.EdgeImports, "package:app", "http/handler.go:4 imports app")
	httpDeclaresHandler := graphEdge("package:http", intelligence.EdgeDeclares, "symbol:http.Handler", "http/handler.go:9 declares Handler")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:domain", intelligence.NodePackage),
			graphNode("symbol:domain.Svc", intelligence.NodeSymbol),
			graphNode("symbol:domain.Other", intelligence.NodeSymbol),
			graphNode("type:domain.Thing", intelligence.NodeType),
			graphNode("package:app", intelligence.NodePackage),
			graphNode("symbol:app.Service", intelligence.NodeSymbol),
			graphNode("package:http", intelligence.NodePackage),
			graphNode("symbol:http.Handler", intelligence.NodeSymbol),
		},
		Edges: []intelligence.Edge{
			domainDeclaresSvc, domainDeclaresOther, domainDeclaresThing,
			appImportsDomain, appDeclaresService,
			httpImportsApp, httpDeclaresHandler,
		},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{})

	t.Run("symbol reaches its package and importers only", func(t *testing.T) {
		result, err := index.Impact("symbol:domain.Svc", query.Options{Depth: 3})
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		want := []string{"package:domain", "package:app", "package:http"}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		for i, wantDistance := range []int{1, 2, 3} {
			if result.Items[i].Distance != wantDistance {
				t.Errorf("item %s distance = %d, want %d", result.Items[i].Node.ID, result.Items[i].Distance, wantDistance)
			}
		}
		checkItemEdge(t, result.Items[0], &domainDeclaresSvc)
		checkItemEdge(t, result.Items[1], &appImportsDomain)
		checkItemEdge(t, result.Items[2], &httpImportsApp)
		for _, item := range result.Items {
			switch item.Node.ID {
			case "symbol:domain.Other", "type:domain.Thing", "symbol:app.Service", "symbol:http.Handler":
				t.Errorf("Impact followed declares forward from a reached package to %s", item.Node.ID)
			}
		}
		if result.Truncated {
			t.Errorf("Truncated = true, want false: %+v", result.Page)
		}
	})

	t.Run("start package follows its declares", func(t *testing.T) {
		result, err := index.Impact("package:domain", query.Options{Depth: 2})
		if err != nil {
			t.Fatalf("Impact: %v", err)
		}
		want := []string{
			"package:app",
			"symbol:domain.Other",
			"symbol:domain.Svc",
			"type:domain.Thing",
			"package:http",
		}
		if got := itemIDs(result.Items); !reflect.DeepEqual(got, want) {
			t.Fatalf("items = %v, want %v", got, want)
		}
		if result.Items[0].Distance != 1 || result.Items[1].Distance != 1 || result.Items[2].Distance != 1 || result.Items[3].Distance != 1 {
			t.Errorf("distance 1 items = %d,%d,%d,%d, want 1",
				result.Items[0].Distance, result.Items[1].Distance, result.Items[2].Distance, result.Items[3].Distance)
		}
		if result.Items[4].Distance != 2 {
			t.Errorf("http package distance = %d, want 2", result.Items[4].Distance)
		}
		checkItemEdge(t, result.Items[0], &appImportsDomain)
		checkItemEdge(t, result.Items[1], &domainDeclaresOther)
		checkItemEdge(t, result.Items[2], &domainDeclaresSvc)
		checkItemEdge(t, result.Items[3], &domainDeclaresThing)
		checkItemEdge(t, result.Items[4], &httpImportsApp)
		for _, item := range result.Items {
			switch item.Node.ID {
			case "symbol:app.Service", "symbol:http.Handler":
				t.Errorf("Impact followed declares forward from a reached package to %s", item.Node.ID)
			}
		}
		if result.Truncated {
			t.Errorf("Truncated = true, want false: %+v", result.Page)
		}
	})
}

func candidateTestsGraph() (intelligence.Graph, map[string]intelligence.Edge) {
	edges := map[string]intelligence.Edge{
		"symbol":  graphEdge("package:app", intelligence.EdgeDeclares, "symbol:app.S", "app/service.go:3 declares S"),
		"appTest": graphEdge("package:app", intelligence.EdgeDeclares, "test:app.TestA", "app/service_test.go:5 declares TestA"),
		"libImp":  graphEdge("package:lib", intelligence.EdgeImports, "package:app", "lib/lib.go:4 imports app"),
		"libTest": graphEdge("package:lib", intelligence.EdgeDeclares, "test:lib.TestLib", "lib/lib_test.go:5 declares TestLib"),
		"refTest": graphEdge("test:other.TestRef", intelligence.EdgeReferences, "package:app", "other/other_test.go:4 imports app"),
		"otherR":  graphEdge("package:other", intelligence.EdgeDeclares, "test:other.TestRef", "other/other_test.go:5 declares TestRef"),
		"otherU":  graphEdge("package:other", intelligence.EdgeDeclares, "test:other.TestU", "other/other_test.go:7 declares TestU"),
	}
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:app", intelligence.NodePackage),
			graphNode("package:lib", intelligence.NodePackage),
			graphNode("package:other", intelligence.NodePackage),
			graphNode("symbol:app.S", intelligence.NodeSymbol),
			graphNode("test:app.TestA", intelligence.NodeTest),
			graphNode("test:lib.TestLib", intelligence.NodeTest),
			graphNode("test:other.TestRef", intelligence.NodeTest),
			graphNode("test:other.TestU", intelligence.NodeTest),
		},
		Edges: []intelligence.Edge{
			edges["symbol"], edges["appTest"], edges["libImp"],
			edges["libTest"], edges["refTest"], edges["otherR"], edges["otherU"],
		},
	}
	return graph, edges
}

func TestAffectedTestsCandidateAndExhaustive(t *testing.T) {
	graph, edges := candidateTestsGraph()
	snapshot := buildSnapshot(t, graph, intelligence.SnapshotMetadata{})

	t.Run("affected packages and referencing tests are candidates", func(t *testing.T) {
		index := mustIndex(t, snapshot, query.Coverage{Complete: true})
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 3})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		want := []string{"test:app.TestA", "test:other.TestRef", "test:lib.TestLib"}
		if got := itemIDs(result.Tests); !reflect.DeepEqual(got, want) {
			t.Fatalf("tests = %v, want %v", got, want)
		}
		if result.Tests[0].Distance != 2 || result.Tests[1].Distance != 2 || result.Tests[2].Distance != 3 {
			t.Errorf("test distances = %d,%d,%d, want 2,2,3",
				result.Tests[0].Distance, result.Tests[1].Distance, result.Tests[2].Distance)
		}
		appTest := edges["appTest"]
		refTest := edges["refTest"]
		libTest := edges["libTest"]
		checkItemEdge(t, result.Tests[0], &appTest)
		checkItemEdge(t, result.Tests[1], &refTest)
		checkItemEdge(t, result.Tests[2], &libTest)
		if result.Selection != query.SelectionCandidate {
			t.Errorf("Selection = %q, want %q", result.Selection, query.SelectionCandidate)
		}
		for _, item := range result.Tests {
			if item.Node.ID == "test:other.TestU" {
				t.Fatal("selected TestU through the selected test's declaring package")
			}
		}
		if result.Truncated {
			t.Errorf("Truncated = true, want false: %+v", result.Page)
		}
	})

	t.Run("incomplete coverage is always candidate", func(t *testing.T) {
		index := mustIndex(t, snapshot, query.Coverage{Complete: false, Reasons: []string{"test package did not load"}})
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 3})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		if result.Selection != query.SelectionCandidate {
			t.Errorf("Selection = %q, want %q despite all tests selected", result.Selection, query.SelectionCandidate)
		}
		if len(result.Tests) != 3 {
			t.Errorf("got %d tests, want 3", len(result.Tests))
		}
	})

	t.Run("complete coverage with an unselected test is still candidate", func(t *testing.T) {
		graph, _ := candidateTestsGraph()
		graph.Nodes = append(graph.Nodes, graphNode("test:other.TestU2", intelligence.NodeTest))
		graph.Edges = append(graph.Edges, graphEdge("package:other", intelligence.EdgeDeclares, "test:other.TestU2", "other/other_test.go:9 declares TestU2"))
		index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 3})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		if result.Selection != query.SelectionCandidate {
			t.Errorf("Selection = %q, want %q when a test in the graph is not selected", result.Selection, query.SelectionCandidate)
		}
	})

	t.Run("complete coverage and every test selected is exhaustive", func(t *testing.T) {
		graph := intelligence.Graph{
			Nodes: []intelligence.Node{
				graphNode("package:app", intelligence.NodePackage),
				graphNode("symbol:app.S", intelligence.NodeSymbol),
				graphNode("test:app.TestA", intelligence.NodeTest),
				graphNode("test:app.TestB", intelligence.NodeTest),
			},
			Edges: []intelligence.Edge{
				graphEdge("package:app", intelligence.EdgeDeclares, "symbol:app.S", "app/service.go:3 declares S"),
				graphEdge("package:app", intelligence.EdgeDeclares, "test:app.TestA", "app/service_test.go:5 declares TestA"),
				graphEdge("package:app", intelligence.EdgeDeclares, "test:app.TestB", "app/service_test.go:9 declares TestB"),
			},
		}
		complete := buildSnapshot(t, graph, intelligence.SnapshotMetadata{})
		index := mustIndex(t, complete, query.Coverage{Complete: true})
		result, err := index.AffectedTests("package:app", query.Options{Depth: 1})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		if got, want := itemIDs(result.Tests), []string{"test:app.TestA", "test:app.TestB"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("tests = %v, want %v", got, want)
		}
		if result.Tests[0].Distance != 1 || result.Tests[1].Distance != 1 {
			t.Errorf("test distances = %d,%d, want 1,1", result.Tests[0].Distance, result.Tests[1].Distance)
		}
		if result.Selection != query.SelectionExhaustive {
			t.Errorf("Selection = %q, want %q", result.Selection, query.SelectionExhaustive)
		}

		incomplete := mustIndex(t, complete, query.Coverage{Complete: false, Reasons: []string{"test package did not load"}})
		candidate, err := incomplete.AffectedTests("package:app", query.Options{Depth: 1})
		if err != nil {
			t.Fatalf("AffectedTests incomplete: %v", err)
		}
		if candidate.Selection != query.SelectionCandidate {
			t.Errorf("Selection with incomplete coverage = %q, want %q", candidate.Selection, query.SelectionCandidate)
		}
	})

	t.Run("exhaustive through a referencing test", func(t *testing.T) {
		graph := intelligence.Graph{
			Nodes: []intelligence.Node{
				graphNode("package:app", intelligence.NodePackage),
				graphNode("package:other", intelligence.NodePackage),
				graphNode("symbol:app.S", intelligence.NodeSymbol),
				graphNode("test:other.TestRef", intelligence.NodeTest),
			},
			Edges: []intelligence.Edge{
				graphEdge("package:app", intelligence.EdgeDeclares, "symbol:app.S", "app/service.go:3 declares S"),
				graphEdge("test:other.TestRef", intelligence.EdgeReferences, "package:app", "other/other_test.go:4 imports app"),
				graphEdge("package:other", intelligence.EdgeDeclares, "test:other.TestRef", "other/other_test.go:5 declares TestRef"),
			},
		}
		index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 3})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		if got, want := itemIDs(result.Tests), []string{"test:other.TestRef"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("tests = %v, want %v", got, want)
		}
		if result.Selection != query.SelectionExhaustive {
			t.Errorf("Selection = %q, want %q", result.Selection, query.SelectionExhaustive)
		}
	})
}

func TestAffectedTestsPaginationStaysExhaustive(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:app", intelligence.NodePackage),
			graphNode("test:app.TestA", intelligence.NodeTest),
			graphNode("test:app.TestB", intelligence.NodeTest),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:app", intelligence.EdgeDeclares, "test:app.TestA", "app/a_test.go:5 declares TestA"),
			graphEdge("package:app", intelligence.EdgeDeclares, "test:app.TestB", "app/b_test.go:5 declares TestB"),
		},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})

	first, err := index.AffectedTests("package:app", query.Options{Depth: 1, PageSize: 1})
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if got, want := itemIDs(first.Tests), []string{"test:app.TestA"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first page tests = %v, want %v", got, want)
	}
	if first.Selection != query.SelectionExhaustive {
		t.Errorf("first page Selection = %q, want %q across all pages", first.Selection, query.SelectionExhaustive)
	}
	if first.NextCursor == "" || !first.TruncatedBySize || !first.Truncated {
		t.Errorf("first page NextCursor=%q TruncatedBySize=%v Truncated=%v, want cursor and true flags",
			first.NextCursor, first.TruncatedBySize, first.Truncated)
	}

	second, err := index.AffectedTests("package:app", query.Options{Depth: 1, PageSize: 1, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if got, want := itemIDs(second.Tests), []string{"test:app.TestB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second page tests = %v, want %v", got, want)
	}
	if second.Selection != query.SelectionExhaustive {
		t.Errorf("second page Selection = %q, want %q across all pages", second.Selection, query.SelectionExhaustive)
	}
	if second.NextCursor != "" || second.Truncated || second.TruncatedBySize {
		t.Errorf("second page NextCursor=%q Truncated=%v TruncatedBySize=%v, want empty false false",
			second.NextCursor, second.Truncated, second.TruncatedBySize)
	}
}

func TestAffectedTestsDepthCoversWholePath(t *testing.T) {
	graph, edges := candidateTestsGraph()
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: false, Reasons: []string{"gap"}})

	t.Run("depth 1 reaches the package but no test", func(t *testing.T) {
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 1})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		if len(result.Tests) != 0 {
			t.Fatalf("tests = %v, want none at depth 1", itemIDs(result.Tests))
		}
		if !result.TruncatedByDepth || !result.Truncated {
			t.Errorf("flags = %+v, want TruncatedByDepth and Truncated", result.Page)
		}
		if result.Selection != query.SelectionCandidate {
			t.Errorf("Selection = %q, want candidate", result.Selection)
		}
	})

	t.Run("depth 2 selects distance 2 tests and cuts distance 3", func(t *testing.T) {
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 2})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		want := []string{"test:app.TestA", "test:other.TestRef"}
		if got := itemIDs(result.Tests); !reflect.DeepEqual(got, want) {
			t.Fatalf("tests = %v, want %v", got, want)
		}
		appTest := edges["appTest"]
		refTest := edges["refTest"]
		checkItemEdge(t, result.Tests[0], &appTest)
		checkItemEdge(t, result.Tests[1], &refTest)
		if !result.TruncatedByDepth || !result.Truncated {
			t.Errorf("flags = %+v, want TruncatedByDepth and Truncated", result.Page)
		}
	})

	t.Run("depth 3 covers the whole path", func(t *testing.T) {
		result, err := index.AffectedTests("symbol:app.S", query.Options{Depth: 3})
		if err != nil {
			t.Fatalf("AffectedTests: %v", err)
		}
		if len(result.Tests) != 3 {
			t.Fatalf("got %d tests, want 3: %v", len(result.Tests), itemIDs(result.Tests))
		}
		if result.Truncated || result.TruncatedByDepth {
			t.Errorf("flags = %+v, want no depth truncation", result.Page)
		}
	})
}

func TestImpactStopsAtTests(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("package:a", intelligence.NodePackage),
			graphNode("package:b", intelligence.NodePackage),
			graphNode("package:c", intelligence.NodePackage),
			graphNode("test:b.TestB", intelligence.NodeTest),
			graphNode("test:c.TestC", intelligence.NodeTest),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:b", intelligence.EdgeDeclares, "test:b.TestB", "b/b_test.go:5 declares TestB"),
			graphEdge("test:b.TestB", intelligence.EdgeReferences, "package:a", "b/b_test.go:3 imports a"),
			graphEdge("package:c", intelligence.EdgeImports, "package:b", "c/c.go:3 imports b"),
			graphEdge("package:c", intelligence.EdgeDeclares, "test:c.TestC", "c/c_test.go:5 declares TestC"),
		},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})

	impact, err := index.Impact("package:a", query.Options{Depth: 5})
	if err != nil {
		t.Fatalf("Impact: %v", err)
	}
	if got, want := itemIDs(impact.Items), []string{"test:b.TestB"}; !reflect.DeepEqual(got, want) {
		t.Errorf("impact of a = %v, want only the test that uses it: %v", got, want)
	}
	affected, err := index.AffectedTests("package:a", query.Options{Depth: 5})
	if err != nil {
		t.Fatalf("AffectedTests: %v", err)
	}
	if got, want := itemIDs(affected.Tests), []string{"test:b.TestB"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tests affected by a = %v, want %v", got, want)
	}

	self, err := index.AffectedTests("test:b.TestB", query.Options{})
	if err != nil {
		t.Fatalf("AffectedTests of a test: %v", err)
	}
	if got, want := itemIDs(self.Tests), []string{"test:b.TestB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("tests affected by a changed test = %v, want itself", got)
	}
	if self.Tests[0].Distance != 0 {
		t.Errorf("distance = %d, want 0", self.Tests[0].Distance)
	}
	checkItemEdge(t, self.Tests[0], nil)
}

func TestAffectedTestsWithoutTestNodesIsNotExhaustive(t *testing.T) {
	graph := intelligence.Graph{Nodes: []intelligence.Node{graphNode("package:a", intelligence.NodePackage)}}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), query.Coverage{Complete: true})
	result, err := index.AffectedTests("package:a", query.Options{})
	if err != nil {
		t.Fatalf("AffectedTests: %v", err)
	}
	if result.Selection != query.SelectionCandidate {
		t.Errorf("Selection = %q, want candidate when no tests were loaded", result.Selection)
	}
	checkCoverage(t, "no tests", result.Coverage, query.Coverage{Reasons: []string{"the graph has no test nodes, so affected tests are unknown"}})
}
