package ingest_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/ingest"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func loadValid(t *testing.T, source ingest.Source) ingest.Result {
	t.Helper()
	result, err := ingest.Load(source)
	if err != nil {
		t.Fatalf("Load(%s): %v", source.Name, err)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("Load(%s) errors: %v", source.Name, result.Errors)
	}
	if problems := result.Graph.Validate(); problems != nil {
		t.Fatalf("Load(%s) produced invalid graph: %v", source.Name, problems)
	}
	return result
}

func nodeByID(t *testing.T, graph intelligence.Graph, id string) intelligence.Node {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("node %q not found in %v", id, nodeIDs(graph))
	return intelligence.Node{}
}

func nodeIDs(graph intelligence.Graph) []string {
	ids := make([]string, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		ids = append(ids, node.ID)
	}
	return ids
}

func errorStrings(errs []error) []string {
	out := make([]string, 0, len(errs))
	for _, err := range errs {
		out = append(out, err.Error())
	}
	return out
}

func assertLoadError(t *testing.T, component ingest.Component, name string, data []byte) string {
	t.Helper()
	result, err := ingest.Load(ingest.Source{Component: component, Name: name, Data: data})
	if err != nil {
		t.Fatalf("Load returned error %v, want source error", err)
	}
	if len(result.Errors) != 1 {
		t.Fatalf("Load errors = %v, want exactly one", result.Errors)
	}
	if len(result.Graph.Nodes) != 0 || len(result.Graph.Edges) != 0 {
		t.Fatalf("bad source added %d nodes and %d edges", len(result.Graph.Nodes), len(result.Graph.Edges))
	}
	message := result.Errors[0].Error()
	if !strings.Contains(message, name) {
		t.Fatalf("error %q does not name source %q", message, name)
	}
	return message
}

func TestStaffettaV050DocumentWithoutConsumesStillLoads(t *testing.T) {
	t.Parallel()

	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentStaffetta,
		Name:      "staffetta-v0.5.0-messages.json",
		Data:      fixture(t, "staffetta-v0.5.0-messages.json"),
	})
	if len(result.Graph.Nodes) != 11 || len(result.Graph.Edges) != 12 {
		t.Fatalf("got %d nodes and %d edges, want the v0.5.0 11 and 12", len(result.Graph.Nodes), len(result.Graph.Edges))
	}
	for _, edge := range result.Graph.Edges {
		if edge.Kind == intelligence.EdgeConsumes {
			t.Errorf("legacy fixture unexpectedly has a consumes edge: %+v", edge)
		}
	}
}

func TestGoldenFixturesMatchSiblingRepos(t *testing.T) {
	cases := []struct {
		name    string
		local   string
		sibling string
	}{
		{name: "container", local: "two-bindings.golden.json", sibling: "container/descriptor/testdata/two-bindings.golden.json"},
		{name: "console", local: "command-handlers.golden.json", sibling: "console/descriptor/testdata/command-handlers.golden.json"},
		{name: "config", local: "config-keys.golden.json", sibling: "config/descriptor/testdata/config-keys.golden.json"},
		{name: "kernel", local: "bundles.golden.json", sibling: "kernel/descriptor/testdata/bundles.golden.json"},
		{name: "http", local: "routes.json", sibling: "http/descriptor/testdata/routes.json"},
		{name: "http graph", local: "http-graph.golden.json", sibling: "http/descriptor/testdata/graph.json"},
		{name: "openapi", local: "descriptors.golden.json", sibling: "openapi/descriptor/testdata/descriptors.golden.json"},
		{name: "validator", local: "create-user.golden", sibling: "validator/descriptor/testdata/create-user.golden"},
		{name: "libretto", local: "document.json", sibling: "libretto/descriptor/testdata/document.json"},
		{name: "staffetta", local: "staffetta-messages.golden.json", sibling: "staffetta/descriptor/testdata/messages.golden.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			local := fixture(t, tc.local)
			siblingPath := filepath.Join("..", "..", filepath.FromSlash(tc.sibling))
			sibling, err := os.ReadFile(siblingPath)
			if os.IsNotExist(err) {
				t.Skipf("sibling fixture %s is not present", siblingPath)
			}
			if err != nil {
				t.Fatalf("read sibling fixture %s: %v", siblingPath, err)
			}
			if !bytes.Equal(local, sibling) {
				t.Fatalf("testdata/%s differs from %s (%d bytes vs %d bytes)", tc.local, siblingPath, len(local), len(sibling))
			}
		})
	}
}

func TestLoadAllComponents(t *testing.T) {
	cases := []struct {
		component ingest.Component
		fixture   string
		nodes     int
		edges     int
	}{
		{component: ingest.ComponentContainer, fixture: "two-bindings.golden.json", nodes: 6, edges: 7},
		{component: ingest.ComponentConsole, fixture: "command-handlers.golden.json", nodes: 8, edges: 4},
		{component: ingest.ComponentConfig, fixture: "config-keys.golden.json", nodes: 2, edges: 0},
		{component: ingest.ComponentKernel, fixture: "bundles.golden.json", nodes: 3, edges: 2},
		{component: ingest.ComponentHTTP, fixture: "routes.json", nodes: 5, edges: 0},
		{component: ingest.ComponentOpenAPI, fixture: "descriptors.golden.json", nodes: 4, edges: 0},
		{component: ingest.ComponentValidator, fixture: "create-user.golden", nodes: 1, edges: 0},
		{component: ingest.ComponentLibretto, fixture: "document.json", nodes: 3, edges: 1},
		{component: ingest.ComponentStaffetta, fixture: "staffetta-messages.golden.json", nodes: 11, edges: 15},
	}
	for _, tc := range cases {
		t.Run(string(tc.component), func(t *testing.T) {
			result := loadValid(t, ingest.Source{
				Component: tc.component,
				Name:      tc.fixture,
				Data:      fixture(t, tc.fixture),
			})
			if len(result.Graph.Nodes) != tc.nodes || len(result.Graph.Edges) != tc.edges {
				t.Fatalf("got %d nodes and %d edges, want %d and %d", len(result.Graph.Nodes), len(result.Graph.Edges), tc.nodes, tc.edges)
			}
			for _, node := range result.Graph.Nodes {
				prefix := node.Kind.IDPrefix() + ":"
				if !strings.HasPrefix(node.ID, prefix) {
					t.Errorf("node %q does not start with prefix %q", node.ID, prefix)
				}
			}
		})
	}
}

func TestLoadMultipleSourcesMergesGraphs(t *testing.T) {
	result, err := ingest.Load(
		ingest.Source{Component: ingest.ComponentConfig, Name: "config.json", Data: fixture(t, "config-keys.golden.json")},
		ingest.Source{Component: ingest.ComponentHTTP, Name: "routes.json", Data: fixture(t, "routes.json")},
		ingest.Source{Component: ingest.ComponentOpenAPI, Name: "openapi.json", Data: fixture(t, "descriptors.golden.json")},
	)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("Load errors: %v", result.Errors)
	}
	if len(result.Graph.Nodes) != 2+5+4 {
		t.Fatalf("got %d nodes, want 11", len(result.Graph.Nodes))
	}
	if problems := result.Graph.Validate(); problems != nil {
		t.Fatalf("invalid graph: %v", problems)
	}
}

func TestRejectsUnknownDocumentSchemaVersion(t *testing.T) {
	cases := []struct {
		name      string
		component ingest.Component
		data      string
	}{
		{
			name:      "container.json",
			component: ingest.ComponentContainer,
			data:      `{"schema_version":2,"nodes":[],"edges":[]}`,
		},
		{
			name:      "console.json",
			component: ingest.ComponentConsole,
			data:      `{"schema_version":"2.0.0","nodes":[],"edges":[]}`,
		},
		{
			name:      "libretto.json",
			component: ingest.ComponentLibretto,
			data:      `{"schema_version":"2.0.0","nodes":[],"edges":[]}`,
		},
		{
			name:      "staffetta.json",
			component: ingest.ComponentStaffetta,
			data:      `{"schema_version":2,"nodes":[],"edges":[]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			message := assertLoadError(t, tc.component, tc.name, []byte(tc.data))
			if !strings.Contains(message, "schema version") {
				t.Fatalf("error %q does not mention schema version", message)
			}
		})
	}
}

func TestRejectsUnknownNodeSchemaVersion(t *testing.T) {
	cases := []struct {
		name      string
		component ingest.Component
		data      string
	}{
		{
			name:      "config.json",
			component: ingest.ComponentConfig,
			data: `[{
				"id": "config-key:app.port",
				"kind": "config key",
				"name": "app.port",
				"schema_version": 2,
				"source_span": {"file": "internal/app/config.go", "start_line": 12, "start_column": 2, "end_line": 12, "end_column": 58}
			}]`,
		},
		{
			name:      "libretto.json",
			component: ingest.ComponentLibretto,
			data: `{
				"schema_version": "1.0.0",
				"nodes": [{
					"schema_version": "2.0.0",
					"id": "libretto/card",
					"kind": "component",
					"name": "Card",
					"span": {"file": "card.lbt", "start_line": 1, "start_column": 1, "end_line": 1, "end_column": 2}
				}],
				"edges": []
			}`,
		},
		{
			name:      "staffetta.json",
			component: ingest.ComponentStaffetta,
			data: `{
				"schema_version": 1,
				"nodes": [{
					"id": "message:users.create",
					"kind": "message",
					"name": "users.create",
					"schema_version": 2
				}],
				"edges": []
			}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			message := assertLoadError(t, tc.component, tc.name, []byte(tc.data))
			if !strings.Contains(message, "schema version") {
				t.Fatalf("error %q does not mention schema version", message)
			}
		})
	}
}

func TestRejectsTrailingData(t *testing.T) {
	data := append(bytes.Clone(fixture(t, "config-keys.golden.json")), []byte("\n{}")...)
	message := assertLoadError(t, ingest.ComponentConfig, "trailing.json", data)
	if !strings.Contains(message, "trailing") {
		t.Fatalf("error %q does not mention trailing data", message)
	}
}

func TestRejectsOversizedSource(t *testing.T) {
	const maxSourceSize = 64 << 20
	data := make([]byte, maxSourceSize+1)
	message := assertLoadError(t, ingest.ComponentConfig, "huge.json", data)
	if !strings.Contains(message, "size") && !strings.Contains(message, "large") && !strings.Contains(message, "maximum") {
		t.Fatalf("error %q does not explain the size limit", message)
	}
}

func TestRejectsUnknownKind(t *testing.T) {
	data := []byte(`{
		"schema_version": 1,
		"nodes": [{"id": "mystery:x", "kind": "mystery", "name": "x", "schema_version": 1}],
		"edges": []
	}`)
	message := assertLoadError(t, ingest.ComponentContainer, "unknown-kind.json", data)
	if !strings.Contains(message, "kind") {
		t.Fatalf("error %q does not mention the kind", message)
	}
}

func TestRejectsWrongIDPrefix(t *testing.T) {
	data := []byte(`[{
		"id": "service:app.port",
		"kind": "config key",
		"name": "app.port",
		"schema_version": 1
	}]`)
	message := assertLoadError(t, ingest.ComponentConfig, "prefix.json", data)
	if !strings.Contains(message, "prefix") && !strings.Contains(message, "id") {
		t.Fatalf("error %q does not mention the ID prefix", message)
	}
}

func TestBadSourceIsolation(t *testing.T) {
	bad := []byte(`[{
		"id": "config-key:bad.port",
		"kind": "config key",
		"name": "bad.port",
		"schema_version": 1
	}] trailing`)
	good := fixture(t, "config-keys.golden.json")
	result, err := ingest.Load(
		ingest.Source{Component: ingest.ComponentConfig, Name: "bad.json", Data: bad},
		ingest.Source{Component: ingest.ComponentConfig, Name: "good.json", Data: good},
	)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(result.Errors) != 1 {
		t.Fatalf("Load errors = %v, want one", result.Errors)
	}
	if !strings.Contains(result.Errors[0].Error(), "bad.json") {
		t.Fatalf("error %q does not name bad.json", result.Errors[0])
	}
	if len(result.Graph.Nodes) != 2 {
		t.Fatalf("got nodes %v, want only the two from good.json", nodeIDs(result.Graph))
	}
	for _, node := range result.Graph.Nodes {
		if node.ID == "config-key:bad.port" {
			t.Fatalf("bad source node leaked into graph")
		}
	}
	nodeByID(t, result.Graph, "config-key:app.port")
	if problems := result.Graph.Validate(); problems != nil {
		t.Fatalf("invalid graph: %v", problems)
	}
}

func TestUnknownComponentIsReturnedError(t *testing.T) {
	result, err := ingest.Load(ingest.Source{
		Component: ingest.Component("jobs"),
		Name:      "jobs.json",
		Data:      []byte(`[]`),
	})
	if err == nil {
		t.Fatal("Load returned nil error for unknown component")
	}
	if !strings.Contains(err.Error(), "jobs") {
		t.Fatalf("error %q does not name the unknown component", err)
	}
	if len(result.Graph.Nodes) != 0 || len(result.Graph.Edges) != 0 {
		t.Fatalf("unknown component returned a graph with %d nodes and %d edges", len(result.Graph.Nodes), len(result.Graph.Edges))
	}
}

func TestUnnamedSourceError(t *testing.T) {
	result, err := ingest.Load(ingest.Source{
		Component: ingest.ComponentConfig,
		Data:      []byte(`[{"id":"config-key:x","kind":"config key","name":"x","schema_version":2}]`),
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(result.Errors) != 1 {
		t.Fatalf("Load errors = %v, want one", result.Errors)
	}
	if !strings.Contains(result.Errors[0].Error(), "<unnamed>") {
		t.Fatalf("error %q does not render <unnamed>", result.Errors[0])
	}
}

func TestLibrettoPrefixRewrite(t *testing.T) {
	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentLibretto,
		Name:      "document.json",
		Data:      fixture(t, "document.json"),
	})
	if len(result.Graph.Nodes) != 3 {
		t.Fatalf("got %d nodes, want 3", len(result.Graph.Nodes))
	}
	cases := []struct {
		id   string
		kind intelligence.NodeKind
		name string
		file string
		line uint32
	}{
		{id: "component:libretto/card", kind: intelligence.NodeComponent, name: "Card", file: "testdata/views/card.lbt", line: 1},
		{id: "slot:libretto/card.body", kind: intelligence.NodeSlot, name: "body", file: "testdata/views/card.lbt", line: 2},
		{id: "template:libretto/landing", kind: intelligence.NodeTemplate, name: "Landing", file: "testdata/views/landing.lbt", line: 1},
	}
	for _, tc := range cases {
		node := nodeByID(t, result.Graph, tc.id)
		if node.Kind != tc.kind || node.Name != tc.name {
			t.Errorf("%s = kind %q name %q, want kind %q name %q", tc.id, node.Kind, node.Name, tc.kind, tc.name)
		}
		if node.SchemaVersion != (contracts.SchemaVersion{Major: 1}) {
			t.Errorf("%s schema version = %v, want 1.0.0", tc.id, node.SchemaVersion)
		}
		if node.SourceSpan.File != tc.file || node.SourceSpan.StartLine != tc.line {
			t.Errorf("%s span = %+v, want file %s line %d", tc.id, node.SourceSpan, tc.file, tc.line)
		}
		if node.ModuleVersion != "0.1.2" {
			t.Errorf("%s module version = %q, want 0.1.2", tc.id, node.ModuleVersion)
		}
	}
	if len(result.Graph.Edges) != 1 {
		t.Fatalf("got %d edges, want 1", len(result.Graph.Edges))
	}
	edge := result.Graph.Edges[0]
	if edge.From != "template:libretto/landing" || edge.Kind != intelligence.EdgeRenders || edge.To != "component:libretto/card" {
		t.Errorf("edge = %+v, want template:libretto/landing renders component:libretto/card", edge)
	}
	if edge.Evidence != "testdata/views/landing.lbt:2" {
		t.Errorf("edge evidence = %q, want testdata/views/landing.lbt:2", edge.Evidence)
	}
	for _, id := range nodeIDs(result.Graph) {
		if !strings.Contains(id, ":libretto/") {
			t.Errorf("node %q was not given a kind prefix", id)
		}
	}
}

func TestLibrettoKeepsVerifiedStatic(t *testing.T) {
	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentLibretto,
		Name:      "document.json",
		Data:      fixture(t, "document.json"),
	})
	if len(result.Graph.Edges) != 1 {
		t.Fatalf("got %d edges, want 1", len(result.Graph.Edges))
	}
	if got := result.Graph.Edges[0].Confidence; got != intelligence.VerifiedStatic {
		t.Fatalf("libretto edge confidence = %s, want verified static", got)
	}
}

func TestKernelRequiresEdges(t *testing.T) {
	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentKernel,
		Name:      "bundles.golden.json",
		Data:      fixture(t, "bundles.golden.json"),
	})
	if len(result.Graph.Edges) != 2 {
		t.Fatalf("got %d edges, want 2: %+v", len(result.Graph.Edges), result.Graph.Edges)
	}
	want := map[string]string{
		"bundle:app.core": "internal/app/bundles.go:12: app.http requires app.core",
		"bundle:app.db":   "internal/app/bundles.go:12: app.http requires app.db",
	}
	for _, edge := range result.Graph.Edges {
		evidence, ok := want[edge.To]
		if !ok {
			t.Errorf("unexpected edge to %q", edge.To)
			continue
		}
		if edge.From != "bundle:app.http" || edge.Kind != intelligence.EdgeReferences || edge.Confidence != intelligence.Declared {
			t.Errorf("edge %+v, want bundle:app.http references %s declared", edge, edge.To)
		}
		if edge.Evidence != evidence {
			t.Errorf("edge evidence = %q, want %q", edge.Evidence, evidence)
		}
		delete(want, edge.To)
	}
	if len(want) != 0 {
		t.Fatalf("missing required edges: %v", want)
	}
}

func TestValidatorNameAfterColon(t *testing.T) {
	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentValidator,
		Name:      "create-user.golden",
		Data:      fixture(t, "create-user.golden"),
	})
	node := nodeByID(t, result.Graph, "validator:create-user")
	if node.Kind != intelligence.NodeValidator || node.Name != "create-user" {
		t.Fatalf("validator node = kind %q name %q, want validator and create-user", node.Kind, node.Name)
	}
	if node.SourceSpan.File != "internal/user/schema.go" || node.SourceSpan.StartLine != 12 {
		t.Errorf("validator span = %+v", node.SourceSpan)
	}

	custom := loadValid(t, ingest.Source{
		Component: ingest.ComponentValidator,
		Name:      "custom.golden",
		Data: []byte(`{
			"schema_version": 1,
			"id": "validator:group:create-user",
			"kind": "validator",
			"source": {"file": "internal/user/schema.go", "start_line": 12, "start_column": 3, "end_line": 27, "end_column": 4}
		}`),
	})
	if got := nodeByID(t, custom.Graph, "validator:group:create-user").Name; got != "group:create-user" {
		t.Fatalf("validator name = %q, want group:create-user", got)
	}
}

func marshalNode(t *testing.T, node intelligence.Node) string {
	t.Helper()
	data, err := json.Marshal(node)
	if err != nil {
		t.Fatalf("marshal node: %v", err)
	}
	return string(data)
}

func marshalGraph(t *testing.T, graph intelligence.Graph) string {
	t.Helper()
	data, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal graph: %v", err)
	}
	return string(data)
}

func assertForbidden(t *testing.T, label, text string, forbidden ...string) {
	t.Helper()
	for _, token := range forbidden {
		if strings.Contains(text, token) {
			t.Errorf("%s contains dropped field %s", label, token)
		}
	}
}

func TestLoadDropsExtraFields(t *testing.T) {
	config := loadValid(t, ingest.Source{
		Component: ingest.ComponentConfig,
		Name:      "config-keys.golden.json",
		Data:      fixture(t, "config-keys.golden.json"),
	})
	assertForbidden(t, "config graph", marshalGraph(t, config.Graph), `"default"`, `"required"`, `"secret"`, `"reloadable"`)
	assertForbidden(t, "config node", marshalNode(t, nodeByID(t, config.Graph, "config-key:app.port")), `"evidence"`)

	kernel := loadValid(t, ingest.Source{
		Component: ingest.ComponentKernel,
		Name:      "bundles.golden.json",
		Data:      fixture(t, "bundles.golden.json"),
	})
	assertForbidden(t, "kernel graph", marshalGraph(t, kernel.Graph), `"roles"`, `"contributions"`, `"opaque"`, "migrate")
	assertForbidden(t, "kernel node", marshalNode(t, nodeByID(t, kernel.Graph, "bundle:app.http")), `"evidence"`, `"requires"`)

	validator := loadValid(t, ingest.Source{
		Component: ingest.ComponentValidator,
		Name:      "create-user.golden",
		Data:      fixture(t, "create-user.golden"),
	})
	assertForbidden(t, "validator graph", marshalGraph(t, validator.Graph), `"constraints"`, `"runtime_only"`, `"schema_keywords"`, "length")
	assertForbidden(t, "validator node", marshalNode(t, nodeByID(t, validator.Graph, "validator:create-user")), `"evidence"`)

	libretto := loadValid(t, ingest.Source{
		Component: ingest.ComponentLibretto,
		Name:      "document.json",
		Data:      fixture(t, "document.json"),
	})
	for _, node := range libretto.Graph.Nodes {
		text := marshalNode(t, node)
		assertForbidden(t, "libretto node "+node.ID, text, `"module":`, "example.com/descriptor", `"confidence"`, `"evidence"`)
	}
}

func TestRejectsDuplicateNode(t *testing.T) {
	data := []byte(`[
		{"id":"config-key:x","kind":"config key","name":"x","schema_version":1},
		{"id":"config-key:x","kind":"config key","name":"x again","schema_version":1}
	]`)
	message := assertLoadError(t, ingest.ComponentConfig, "duplicate.json", data)
	if !strings.Contains(message, "duplicate") {
		t.Fatalf("error %q does not mention duplicate", message)
	}
}

func TestRejectsMalformedSpan(t *testing.T) {
	data := []byte(`[{
		"id": "config-key:x",
		"kind": "config key",
		"name": "x",
		"schema_version": 1,
		"source_span": {"file": "internal/app/config.go", "start_line": 0}
	}]`)
	message := assertLoadError(t, ingest.ComponentConfig, "span.json", data)
	if !strings.Contains(message, "span") {
		t.Fatalf("error %q does not mention the span", message)
	}
}

func TestRejectsMissingEdgeEndpoint(t *testing.T) {
	data := []byte(`{
		"schema_version": 1,
		"nodes": [{
			"id": "binding:*app.UserService",
			"kind": "binding",
			"name": "*app.UserService",
			"schema_version": 1
		}],
		"edges": [{
			"from": "binding:*app.UserService",
			"kind": "binds",
			"to": "service:*app.UserService",
			"confidence": "declared",
			"evidence": "internal/app/container.go:13"
		}]
	}`)
	message := assertLoadError(t, ingest.ComponentContainer, "endpoints.json", data)
	if !strings.Contains(message, "service:*app.UserService") && !strings.Contains(message, "endpoint") {
		t.Fatalf("error %q does not mention the missing endpoint", message)
	}
}

func TestLibrettoRejectsUnknownEdgeEndpoint(t *testing.T) {
	data := []byte(`{
		"schema_version": "1.0.0",
		"nodes": [{
			"schema_version": "1.0.0",
			"id": "libretto/card",
			"kind": "component",
			"name": "Card",
			"span": {"file": "card.lbt", "start_line": 1, "start_column": 1, "end_line": 1, "end_column": 2}
		}],
		"edges": [{
			"from": "libretto/card",
			"kind": "renders",
			"to": "libretto/missing",
			"confidence": "verified static",
			"evidence": "card.lbt:2"
		}]
	}`)
	message := assertLoadError(t, ingest.ComponentLibretto, "libretto-endpoint.json", data)
	if !strings.Contains(message, "libretto/missing") && !strings.Contains(message, "endpoint") {
		t.Fatalf("error %q does not mention the missing endpoint", message)
	}
}

func TestRejectsNullDocument(t *testing.T) {
	for _, component := range []ingest.Component{ingest.ComponentConfig, ingest.ComponentKernel, ingest.ComponentHTTP, ingest.ComponentOpenAPI} {
		assertLoadError(t, component, "null.json", []byte(" null\n"))
	}
}

func TestLibrettoRejectsSharedIDAcrossKinds(t *testing.T) {
	assertLoadError(t, ingest.ComponentLibretto, "shared.json", []byte(`{"schema_version":"1.0.0","nodes":[
		{"schema_version":"1.0.0","id":"libretto/card","kind":"component","name":"Card","span":{"file":"card.lbt","start_line":1,"start_column":1,"end_line":1,"end_column":2}},
		{"schema_version":"1.0.0","id":"libretto/card","kind":"template","name":"Card","span":{"file":"card.lbt","start_line":1,"start_column":1,"end_line":1,"end_column":2}}
	],"edges":[]}`))
}

// TestHTTPV020ArrayStillLoads keeps the old array of nodes working after the
// object graph format arrived.
func TestHTTPV020ArrayStillLoads(t *testing.T) {
	t.Parallel()

	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentHTTP,
		Name:      "routes.json",
		Data:      fixture(t, "routes.json"),
	})
	if len(result.Graph.Nodes) != 5 || len(result.Graph.Edges) != 0 {
		t.Fatalf("got %d nodes and %d edges, want 5 and 0", len(result.Graph.Nodes), len(result.Graph.Edges))
	}
	route := nodeByID(t, result.Graph, "route:users.create")
	if route.Kind != intelligence.NodeRoute || route.SourceSpan.File != "internal/users/routes.go" {
		t.Errorf("route = %+v, want route with its source", route)
	}
}

// TestHTTPGraphDocumentLoads reads the object graph http v0.3.0 produces, with
// its handler and permission nodes and its declared edges.
func TestHTTPGraphDocumentLoads(t *testing.T) {
	t.Parallel()

	result := loadValid(t, ingest.Source{
		Component: ingest.ComponentHTTP,
		Name:      "http-graph.golden.json",
		Data:      fixture(t, "http-graph.golden.json"),
	})
	if len(result.Graph.Nodes) != 8 || len(result.Graph.Edges) != 6 {
		t.Fatalf("got %d nodes and %d edges, want 8 and 6", len(result.Graph.Nodes), len(result.Graph.Edges))
	}
	route := nodeByID(t, result.Graph, "route:users.create")
	if route.Kind != intelligence.NodeRoute || route.SourceSpan.File != "internal/users/routes.go" || route.SourceSpan.StartLine != 12 {
		t.Errorf("route = %+v, want users.create with its source span", route)
	}
	handler := nodeByID(t, result.Graph, "handler:controller.Create")
	if handler.Kind != intelligence.NodeHandler || !handler.SourceSpan.IsZero() {
		t.Errorf("handler = %+v, want handler with an empty source", handler)
	}
	permission := nodeByID(t, result.Graph, "permission:users.write")
	if permission.Kind != intelligence.NodePermission || !permission.SourceSpan.IsZero() {
		t.Errorf("permission = %+v, want permission with an empty source", permission)
	}
	dto := nodeByID(t, result.Graph, "dto:descriptor_test.userResponse")
	if dto.Kind != intelligence.NodeDTO || !dto.SourceSpan.IsZero() {
		t.Errorf("DTO = %+v, want DTO with an empty source", dto)
	}
	wantEdges := []struct {
		from string
		kind intelligence.EdgeKind
		to   string
	}{
		{from: "route:users.create", kind: intelligence.EdgeHandles, to: "handler:controller.Create"},
		{from: "route:users.create", kind: intelligence.EdgeAccepts, to: "dto:descriptor_test.createUserRequest"},
		{from: "route:users.create", kind: intelligence.EdgeReturns, to: "dto:descriptor_test.userResponse"},
		{from: "route:users.create", kind: intelligence.EdgeAuthorizes, to: "permission:users.write"},
		{from: "route:health.get", kind: intelligence.EdgeHandles, to: "handler:controller.Health"},
		{from: "route:health.get", kind: intelligence.EdgeReturns, to: "dto:descriptor_test.healthResponse"},
	}
	for _, want := range wantEdges {
		found := false
		for _, edge := range result.Graph.Edges {
			if edge.From == want.from && edge.Kind == want.kind && edge.To == want.to {
				found = true
				if edge.Confidence != intelligence.Declared {
					t.Errorf("edge %+v confidence = %s, want declared", want, edge.Confidence)
				}
				if edge.Evidence == "" {
					t.Errorf("edge %+v has empty evidence", want)
				}
			}
		}
		if !found {
			t.Errorf("missing edge %s -%s-> %s", want.from, want.kind, want.to)
		}
	}
}

func TestHTTPGraphRefusesBadDocuments(t *testing.T) {
	t.Parallel()

	validRouteNode := `{"schema_version":1,"id":"route:r","kind":"route","name":"r","source":{"file":"users/routes.go","start_line":1,"start_column":1,"end_line":1,"end_column":2}}`
	cases := []struct {
		name     string
		data     string
		contains []string
	}{
		{
			name:     "missing document schema version",
			data:     `{"nodes":[],"edges":[]}`,
			contains: []string{"schema version"},
		},
		{
			name:     "unknown document schema version",
			data:     `{"schema_version":2,"nodes":[],"edges":[]}`,
			contains: []string{"schema version"},
		},
		{
			name:     "unknown node schema version",
			data:     `{"schema_version":1,"nodes":[{"schema_version":2,"id":"route:r","kind":"route","name":"r"}],"edges":[]}`,
			contains: []string{"schema version"},
		},
		{
			name:     "unknown kind",
			data:     `{"schema_version":1,"nodes":[{"schema_version":1,"id":"mystery:x","kind":"mystery","name":"x"}],"edges":[]}`,
			contains: []string{"kind"},
		},
		{
			name:     "wrong ID prefix",
			data:     `{"schema_version":1,"nodes":[{"schema_version":1,"id":"handler:h","kind":"route","name":"h"}],"edges":[]}`,
			contains: []string{"prefix"},
		},
		{
			name:     "malformed span",
			data:     `{"schema_version":1,"nodes":[{"schema_version":1,"id":"route:r","kind":"route","name":"r","source":{"file":"users/routes.go","start_line":0}}],"edges":[]}`,
			contains: []string{"span"},
		},
		{
			name:     "duplicate node",
			data:     `{"schema_version":1,"nodes":[` + validRouteNode + `,` + validRouteNode + `],"edges":[]}`,
			contains: []string{"duplicate"},
		},
		{
			name:     "missing edge endpoint",
			data:     `{"schema_version":1,"nodes":[` + validRouteNode + `],"edges":[{"from":"route:r","kind":"handles","to":"handler:missing","confidence":"declared","evidence":"users/routes.go:1 registers r"}]}`,
			contains: []string{"handler:missing"},
		},
		{
			name:     "null",
			data:     " null\n",
			contains: []string{"null"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := assertLoadError(t, ingest.ComponentHTTP, "bad-http.json", []byte(tc.data))
			for _, want := range tc.contains {
				if !strings.Contains(message, want) {
					t.Errorf("error %q does not contain %q", message, want)
				}
			}
		})
	}
}

func TestHTTPGraphRefusesTrailingData(t *testing.T) {
	t.Parallel()

	data := append(bytes.Clone(fixture(t, "http-graph.golden.json")), []byte("\n{}")...)
	message := assertLoadError(t, ingest.ComponentHTTP, "http-trailing.json", data)
	if !strings.Contains(message, "trailing") {
		t.Fatalf("error %q does not mention trailing data", message)
	}
}

func TestStaffettaGraphRefusesBadDocuments(t *testing.T) {
	t.Parallel()

	validMessage := `{"id":"message:users.create","kind":"message","name":"users.create","schema_version":1,"source_span":{"file":"internal/users/bus.go","start_line":1}}`
	cases := []struct {
		name     string
		data     string
		contains []string
	}{
		{
			name:     "duplicate node",
			data:     `{"schema_version":1,"nodes":[` + validMessage + `,` + validMessage + `],"edges":[]}`,
			contains: []string{"duplicate"},
		},
		{
			name:     "missing edge endpoint",
			data:     `{"schema_version":1,"nodes":[` + validMessage + `],"edges":[{"from":"message:users.create","kind":"handles","to":"handler:missing","confidence":"declared","evidence":"internal/users/bus.go:1 registers users.create v1"}]}`,
			contains: []string{"handler:missing"},
		},
		{
			name:     "null",
			data:     " null\n",
			contains: []string{"null"},
		},
		{
			name:     "unknown kind",
			data:     `{"schema_version":1,"nodes":[{"id":"message:users.create","kind":"gadget","name":"users.create","schema_version":1}],"edges":[]}`,
			contains: []string{"kind"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			message := assertLoadError(t, ingest.ComponentStaffetta, "bad-staffetta.json", []byte(tc.data))
			for _, want := range tc.contains {
				if !strings.Contains(message, want) {
					t.Errorf("error %q does not contain %q", message, want)
				}
			}
		})
	}
}

func TestStaffettaGraphRefusesTrailingDataAndOversizedSource(t *testing.T) {
	t.Parallel()

	data := append(bytes.Clone(fixture(t, "staffetta-messages.golden.json")), []byte("\n{}")...)
	message := assertLoadError(t, ingest.ComponentStaffetta, "staffetta-trailing.json", data)
	if !strings.Contains(message, "trailing") {
		t.Fatalf("error %q does not mention trailing data", message)
	}

	const maxSourceSize = 64 << 20
	huge := make([]byte, maxSourceSize+1)
	message = assertLoadError(t, ingest.ComponentStaffetta, "staffetta-huge.json", huge)
	if !strings.Contains(message, "size") && !strings.Contains(message, "large") && !strings.Contains(message, "maximum") {
		t.Fatalf("error %q does not explain the size limit", message)
	}
}

func TestHTTPGraphRefusesOversizedSource(t *testing.T) {
	t.Parallel()

	const maxSourceSize = 64 << 20
	data := make([]byte, maxSourceSize+1)
	message := assertLoadError(t, ingest.ComponentHTTP, "http-huge.json", data)
	if !strings.Contains(message, "size") && !strings.Contains(message, "large") && !strings.Contains(message, "maximum") {
		t.Fatalf("error %q does not explain the size limit", message)
	}
}
