package ingest_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/ingest"
)

func version(major, minor, patch uint32) contracts.SchemaVersion {
	return contracts.SchemaVersion{Major: major, Minor: minor, Patch: patch}
}

func spanAt(file string, line uint32) contracts.SourceSpan {
	return contracts.SourceSpan{
		File:        file,
		StartLine:   line,
		StartColumn: 1,
		EndLine:     line,
		EndColumn:   10,
	}
}

func mergeValid(t *testing.T, graphs ...intelligence.Graph) ingest.Result {
	t.Helper()
	result, err := ingest.Merge(graphs...)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if problems := result.Graph.Validate(); problems != nil {
		t.Fatalf("Merge produced invalid graph: %v", problems)
	}
	return result
}

func TestMergeDeduplicatesAndFillsEmptyFields(t *testing.T) {
	full := intelligence.Node{
		ID:            "route:users.list",
		Kind:          intelligence.NodeRoute,
		Name:          "users.list",
		SchemaVersion: version(1, 0, 0),
		SourceSpan:    spanAt("internal/users/routes.go", 12),
		ModuleVersion: "v1.0.0",
		Revision:      "rev-a",
	}
	empty := intelligence.Node{ID: "route:users.list", Kind: intelligence.NodeRoute}
	g1 := intelligence.Graph{Nodes: []intelligence.Node{full}}
	g2 := intelligence.Graph{Nodes: []intelligence.Node{empty}}
	for _, order := range [][]intelligence.Graph{{g1, g2}, {g2, g1}, {g1, g1, g2}} {
		result := mergeValid(t, order...)
		if len(result.Errors) != 0 {
			t.Fatalf("Merge errors = %v, want none", result.Errors)
		}
		if len(result.Graph.Nodes) != 1 {
			t.Fatalf("got %d nodes, want 1", len(result.Graph.Nodes))
		}
		if got := result.Graph.Nodes[0]; got != full {
			t.Fatalf("node = %+v, want %+v", got, full)
		}
	}
}

func TestMergeConflictsOrderIndependent(t *testing.T) {
	node := func(name, module, revision string, schema contracts.SchemaVersion, source contracts.SourceSpan) intelligence.Graph {
		return intelligence.Graph{Nodes: []intelligence.Node{{
			ID:            "route:users.list",
			Kind:          intelligence.NodeRoute,
			Name:          name,
			SchemaVersion: schema,
			SourceSpan:    source,
			ModuleVersion: module,
			Revision:      contracts.Revision(revision),
		}}}
	}
	gA := node("zebra", "v2", "rev-z", version(1, 2, 0), spanAt("z.go", 1))
	gB := node("alpha", "v1", "rev-a", version(1, 0, 0), spanAt("a.go", 2))
	gC := node("middle", "v1.5", "rev-b", version(1, 1, 0), spanAt("m.go", 1))

	orders := [][]int{
		{0, 1, 2},
		{0, 2, 1},
		{1, 0, 2},
		{1, 2, 0},
		{2, 0, 1},
		{2, 1, 0},
	}
	graphs := []intelligence.Graph{gA, gB, gC}
	var wantGraph string
	var wantErrors []string
	for i, order := range orders {
		inputs := make([]intelligence.Graph, 0, len(order))
		for _, index := range order {
			inputs = append(inputs, graphs[index])
		}
		result := mergeValid(t, inputs...)
		if len(result.Graph.Nodes) != 1 {
			t.Fatalf("order %v: got %d nodes, want 1", order, len(result.Graph.Nodes))
		}
		gotNode := result.Graph.Nodes[0]
		if gotNode.Name != "alpha" || gotNode.ModuleVersion != "v1" || gotNode.Revision != "rev-a" {
			t.Errorf("order %v: node = %+v, want lexicographically smallest strings", order, gotNode)
		}
		if gotNode.SchemaVersion != version(1, 0, 0) {
			t.Errorf("order %v: schema version = %v, want 1.0.0", order, gotNode.SchemaVersion)
		}
		if gotNode.SourceSpan != spanAt("a.go", 2) {
			t.Errorf("order %v: span = %+v, want a.go:2", order, gotNode.SourceSpan)
		}
		if len(result.Errors) != 5 {
			t.Errorf("order %v: got %d conflict errors, want 5: %v", order, len(result.Errors), result.Errors)
		}
		for _, message := range errorStrings(result.Errors) {
			if !strings.Contains(message, "route:users.list") {
				t.Errorf("order %v: error %q does not name the node", order, message)
			}
		}
		graphJSON := marshalGraph(t, result.Graph)
		errs := errorStrings(result.Errors)
		if i == 0 {
			wantGraph = graphJSON
			wantErrors = errs
			continue
		}
		if graphJSON != wantGraph {
			t.Errorf("order %v: graph JSON differs\n got %s\nwant %s", order, graphJSON, wantGraph)
		}
		if strings.Join(errs, "\n") != strings.Join(wantErrors, "\n") {
			t.Errorf("order %v: errors differ\n got %v\nwant %v", order, errs, wantErrors)
		}
	}
}

func TestMergeSameIDDifferentKindConflict(t *testing.T) {
	g1 := intelligence.Graph{Nodes: []intelligence.Node{{
		ID:            "thing:x",
		Kind:          intelligence.NodeRoute,
		Name:          "route",
		SchemaVersion: version(1, 0, 0),
		SourceSpan:    spanAt("routes.go", 1),
	}}}
	g2 := intelligence.Graph{Nodes: []intelligence.Node{{
		ID:            "thing:x",
		Kind:          intelligence.NodeDTO,
		Name:          "dto",
		SchemaVersion: version(1, 0, 0),
		SourceSpan:    spanAt("dto.go", 1),
	}}}
	for _, inputs := range [][]intelligence.Graph{{g1, g2}, {g2, g1}} {
		result := mergeValid(t, inputs...)
		if len(result.Errors) != 1 {
			t.Fatalf("got %d errors, want 1: %v", len(result.Errors), result.Errors)
		}
		if !strings.Contains(result.Errors[0].Error(), "thing:x") {
			t.Errorf("error %q does not name the node", result.Errors[0])
		}
		if len(result.Graph.Nodes) != 1 {
			t.Fatalf("got %d nodes, want 1", len(result.Graph.Nodes))
		}
		if got := result.Graph.Nodes[0]; got.Kind != intelligence.NodeDTO || got.Name != "dto" {
			t.Fatalf("kept node = kind %q name %q, want lexicographically smaller kind DTO", got.Kind, got.Name)
		}
	}
}

func TestMergeEdgeWinner(t *testing.T) {
	nodes := []intelligence.Node{
		{ID: "handler:a", Kind: intelligence.NodeHandler, Name: "a", SchemaVersion: version(1, 0, 0), SourceSpan: spanAt("handler.go", 1)},
		{ID: "dto:b", Kind: intelligence.NodeDTO, Name: "b", SchemaVersion: version(1, 0, 0), SourceSpan: spanAt("dto.go", 1)},
	}
	graphWith := func(confidence intelligence.Confidence, evidence string) intelligence.Graph {
		return intelligence.Graph{
			Nodes: nodes,
			Edges: []intelligence.Edge{{
				From:       "handler:a",
				Kind:       intelligence.EdgeAccepts,
				To:         "dto:b",
				Confidence: confidence,
				Evidence:   evidence,
			}},
		}
	}
	inferred := graphWith(intelligence.Inferred, "a")
	declaredZ := graphWith(intelligence.Declared, "z")
	declaredB := graphWith(intelligence.Declared, "b")
	for _, inputs := range [][]intelligence.Graph{
		{inferred, declaredZ, declaredB},
		{declaredB, inferred, declaredZ},
		{declaredZ, declaredB, inferred},
	} {
		result := mergeValid(t, inputs...)
		if len(result.Errors) != 0 {
			t.Fatalf("Merge errors = %v, want none", result.Errors)
		}
		if len(result.Graph.Edges) != 1 {
			t.Fatalf("got %d edges, want 1", len(result.Graph.Edges))
		}
		edge := result.Graph.Edges[0]
		if edge.Confidence != intelligence.Declared || edge.Evidence != "b" {
			t.Fatalf("winner = confidence %s evidence %q, want declared and b", edge.Confidence, edge.Evidence)
		}
	}

	verified := graphWith(intelligence.VerifiedStatic, "zzz")
	weak := graphWith(intelligence.Unknown, "aaa")
	result := mergeValid(t, weak, verified)
	if len(result.Graph.Edges) != 1 {
		t.Fatalf("got %d edges, want 1", len(result.Graph.Edges))
	}
	if got := result.Graph.Edges[0]; got.Confidence != intelligence.VerifiedStatic || got.Evidence != "zzz" {
		t.Fatalf("winner = confidence %s evidence %q, want verified static even with larger evidence", got.Confidence, got.Evidence)
	}
}

func TestMergeInvalidGraphContributesNothing(t *testing.T) {
	valid := intelligence.Graph{Nodes: []intelligence.Node{{
		ID:            "route:valid",
		Kind:          intelligence.NodeRoute,
		Name:          "valid",
		SchemaVersion: version(1, 0, 0),
		SourceSpan:    spanAt("routes.go", 1),
	}}}
	invalid := intelligence.Graph{
		Nodes: []intelligence.Node{{
			ID:            "route:bad",
			Kind:          intelligence.NodeRoute,
			Name:          "bad",
			SchemaVersion: version(1, 0, 0),
		}},
		Edges: []intelligence.Edge{{
			From:       "route:bad",
			Kind:       intelligence.EdgeReferences,
			To:         "route:missing",
			Confidence: intelligence.Declared,
			Evidence:   "routes.go:2",
		}},
	}
	for _, inputs := range [][]intelligence.Graph{{invalid, valid}, {valid, invalid}} {
		result := mergeValid(t, inputs...)
		if len(result.Errors) != 1 {
			t.Fatalf("got %d errors, want 1: %v", len(result.Errors), result.Errors)
		}
		if len(result.Graph.Nodes) != 1 || result.Graph.Nodes[0].ID != "route:valid" {
			t.Fatalf("got nodes %v, want only route:valid", nodeIDs(result.Graph))
		}
		if len(result.Graph.Edges) != 0 {
			t.Fatalf("got %d edges, want 0", len(result.Graph.Edges))
		}
	}
}

func TestMergeLinksConstructorToSymbol(t *testing.T) {
	constructors := intelligence.Graph{Nodes: []intelligence.Node{
		{
			ID:            "constructor:example.com/app.NewUserService",
			Kind:          intelligence.NodeConstructor,
			Name:          "NewUserService",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/container.go", 13),
		},
		{
			ID:            "constructor:example.com/app.Other",
			Kind:          intelligence.NodeConstructor,
			Name:          "Other",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/container.go", 14),
		},
	}}
	symbols := intelligence.Graph{Nodes: []intelligence.Node{{
		ID:            "symbol:example.com/app.NewUserService",
		Kind:          intelligence.NodeSymbol,
		Name:          "NewUserService",
		SchemaVersion: version(1, 0, 0),
		SourceSpan:    spanAt("internal/app/service.go", 10),
	}}}
	result := mergeValid(t, constructors, symbols)
	if len(result.Errors) != 0 {
		t.Fatalf("Merge errors = %v, want none", result.Errors)
	}
	if len(result.Graph.Edges) != 1 {
		t.Fatalf("got %d edges, want 1: %+v", len(result.Graph.Edges), result.Graph.Edges)
	}
	edge := result.Graph.Edges[0]
	if edge.From != "constructor:example.com/app.NewUserService" ||
		edge.Kind != intelligence.EdgeReferences ||
		edge.To != "symbol:example.com/app.NewUserService" ||
		edge.Confidence != intelligence.Declared {
		t.Fatalf("link edge = %+v, want constructor references symbol declared", edge)
	}
	if !strings.Contains(edge.Evidence, "constructor:example.com/app.NewUserService") ||
		!strings.Contains(edge.Evidence, "symbol:example.com/app.NewUserService") {
		t.Fatalf("evidence %q does not name both nodes", edge.Evidence)
	}
}

func TestMergeSymbolAcceptsFullAndShortNames(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		id    string
		short string
		long  string
	}{
		{
			name:  "function",
			id:    "symbol:example.com/app/users.Publish",
			short: "Publish",
			long:  "example.com/app/users.Publish",
		},
		{
			name:  "method with dotted import path",
			id:    "symbol:example.com/app/yaml.v3.Controller.Get",
			short: "Controller.Get",
			long:  "example.com/app/yaml.v3.Controller.Get",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			shortGraph := intelligence.Graph{Nodes: []intelligence.Node{{
				ID:            tc.id,
				Kind:          intelligence.NodeSymbol,
				Name:          tc.short,
				SchemaVersion: version(1, 0, 0),
				SourceSpan:    spanAt("internal/users/bus.go", 12),
			}}}
			longGraph := intelligence.Graph{Nodes: []intelligence.Node{{
				ID:            tc.id,
				Kind:          intelligence.NodeSymbol,
				Name:          tc.long,
				SchemaVersion: version(1, 0, 0),
			}}}
			for _, inputs := range [][]intelligence.Graph{{shortGraph, longGraph}, {longGraph, shortGraph}} {
				result := mergeValid(t, inputs...)
				if len(result.Errors) != 0 {
					t.Fatalf("Merge errors = %v, want none", result.Errors)
				}
				if len(result.Graph.Nodes) != 1 || result.Graph.Nodes[0].Name != tc.short {
					t.Fatalf("merged nodes = %+v, want one named %q", result.Graph.Nodes, tc.short)
				}
			}
		})
	}
}

func TestMergeSymbolUnrelatedNamesConflict(t *testing.T) {
	t.Parallel()

	graphA := intelligence.Graph{Nodes: []intelligence.Node{{
		ID:   "symbol:example.com/app.Publish",
		Kind: intelligence.NodeSymbol,
		Name: "Publish",
	}}}
	graphB := intelligence.Graph{Nodes: []intelligence.Node{{
		ID:   "symbol:example.com/app.Publish",
		Kind: intelligence.NodeSymbol,
		Name: "SomethingElse",
	}}}
	result := mergeValid(t, graphA, graphB)
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Error(), "conflicting name") {
		t.Fatalf("Merge errors = %v, want one conflicting name", result.Errors)
	}
}

func TestMergePackageDeclaresUniqueDirectory(t *testing.T) {
	graph := intelligence.Graph{Nodes: []intelligence.Node{
		{
			ID:            "package:example.com/app",
			Kind:          intelligence.NodePackage,
			Name:          "app",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/app.go", 1),
		},
		{
			ID:            "route:users.list",
			Kind:          intelligence.NodeRoute,
			Name:          "users.list",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/routes.go", 12),
		},
		{
			ID:            "config-key:app.port",
			Kind:          intelligence.NodeConfigKey,
			Name:          "app.port",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/config.go", 5),
		},
		{
			ID:            "type:example.com/other",
			Kind:          intelligence.NodeType,
			Name:          "other",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/other/other.go", 3),
		},
	}}
	result := mergeValid(t, graph)
	if len(result.Errors) != 0 {
		t.Fatalf("Merge errors = %v, want none", result.Errors)
	}
	if len(result.Graph.Edges) != 2 {
		t.Fatalf("got %d edges, want 2: %+v", len(result.Graph.Edges), result.Graph.Edges)
	}
	want := map[string]string{
		"route:users.list":    "internal/app/routes.go:12",
		"config-key:app.port": "internal/app/config.go:5",
	}
	for _, edge := range result.Graph.Edges {
		wantEvidence, ok := want[edge.To]
		if !ok {
			t.Errorf("unexpected declares edge %+v", edge)
			continue
		}
		if edge.From != "package:example.com/app" || edge.Kind != intelligence.EdgeDeclares || edge.Confidence != intelligence.Inferred {
			t.Errorf("edge = %+v, want package declares %s inferred", edge, edge.To)
		}
		if !strings.Contains(edge.Evidence, wantEvidence) || !strings.Contains(edge.Evidence, edge.To) {
			t.Errorf("evidence %q does not contain %q and node ID %q", edge.Evidence, wantEvidence, edge.To)
		}
		delete(want, edge.To)
	}
	if len(want) != 0 {
		t.Fatalf("missing declares edges: %v", want)
	}
}

func TestMergeSkipsAmbiguousPackageDirectory(t *testing.T) {
	graph := intelligence.Graph{Nodes: []intelligence.Node{
		{
			ID:            "package:example.com/app",
			Kind:          intelligence.NodePackage,
			Name:          "app",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/app.go", 1),
		},
		{
			ID:            "package:example.com/app/internal",
			Kind:          intelligence.NodePackage,
			Name:          "internal",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/internal.go", 1),
		},
		{
			ID:            "route:users.list",
			Kind:          intelligence.NodeRoute,
			Name:          "users.list",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/routes.go", 12),
		},
	}}
	result := mergeValid(t, graph)
	if len(result.Graph.Edges) != 0 {
		t.Fatalf("got edges %+v, want none for an ambiguous package directory", result.Graph.Edges)
	}
}

func TestMergeSkipsAbsoluteRelativeMismatch(t *testing.T) {
	cases := []struct {
		name        string
		packageFile string
		nodeFile    string
	}{
		{name: "absolute package", packageFile: "/repo/internal/app/app.go", nodeFile: "internal/app/routes.go"},
		{name: "relative package", packageFile: "internal/app/app.go", nodeFile: "/repo/internal/app/routes.go"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			graph := intelligence.Graph{Nodes: []intelligence.Node{
				{
					ID:            "package:example.com/app",
					Kind:          intelligence.NodePackage,
					Name:          "app",
					SchemaVersion: version(1, 0, 0),
					SourceSpan:    spanAt(tc.packageFile, 1),
				},
				{
					ID:            "route:users.list",
					Kind:          intelligence.NodeRoute,
					Name:          "users.list",
					SchemaVersion: version(1, 0, 0),
					SourceSpan:    spanAt(tc.nodeFile, 12),
				},
			}}
			result := mergeValid(t, graph)
			if len(result.Graph.Edges) != 0 {
				t.Fatalf("got edges %+v, want none when one path is absolute and the other is relative", result.Graph.Edges)
			}
		})
	}
}

func TestMergeDoesNotLinkServiceToType(t *testing.T) {
	graph := intelligence.Graph{Nodes: []intelligence.Node{
		{
			ID:            "service:*app.UserService",
			Kind:          intelligence.NodeService,
			Name:          "*app.UserService",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/container.go", 13),
		},
		{
			ID:            "type:app.UserService",
			Kind:          intelligence.NodeType,
			Name:          "UserService",
			SchemaVersion: version(1, 0, 0),
			SourceSpan:    spanAt("internal/app/service.go", 10),
		},
	}}
	result := mergeValid(t, graph)
	if len(result.Graph.Nodes) != 2 {
		t.Fatalf("got %d nodes, want 2", len(result.Graph.Nodes))
	}
	if len(result.Graph.Edges) != 0 {
		t.Fatalf("got edges %+v, want no link from a service to a type", result.Graph.Edges)
	}
}

func TestMergeKeepsDifferentDTOIDsSeparate(t *testing.T) {
	graph := intelligence.Graph{Nodes: []intelligence.Node{
		{
			ID:            "dto:User",
			Kind:          intelligence.NodeDTO,
			Name:          "User",
			SchemaVersion: version(1, 0, 0),
		},
		{
			ID:            "dto:app.User",
			Kind:          intelligence.NodeDTO,
			Name:          "app.User",
			SchemaVersion: version(1, 0, 0),
		},
	}}
	result := mergeValid(t, graph)
	if len(result.Graph.Nodes) != 2 {
		t.Fatalf("got nodes %v, want both DTO IDs kept separate", nodeIDs(result.Graph))
	}
	if len(result.Graph.Edges) != 0 {
		t.Fatalf("got edges %+v, want none", result.Graph.Edges)
	}
	data, err := json.Marshal(result.Graph)
	if err != nil {
		t.Fatalf("marshal graph: %v", err)
	}
	if !strings.Contains(string(data), "dto:User") || !strings.Contains(string(data), "dto:app.User") {
		t.Fatalf("graph %s lost one of the DTO IDs", data)
	}
}
