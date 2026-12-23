package query_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/analyze"
	"github.com/concertalis/intelligence/ingest"
	"github.com/concertalis/intelligence/query"
	"github.com/concertalis/intelligence/rules"
)

const staffettaFixtureGoMod = `module example.com/shop

go 1.27
`

const staffettaFixtureUsers = `package users

import "context"

type CreateUser struct {
	Name string
}

type UserResponse struct {
	ID string
}

func CreateUserHandler(context.Context, CreateUser) (UserResponse, error) {
	return UserResponse{}, nil
}

func GetUserHandler(context.Context, CreateUser) (UserResponse, error) {
	return UserResponse{}, nil
}

func OnUserChanged(context.Context, CreateUser) error {
	return nil
}

func AuditUserChanged(context.Context, CreateUser) error {
	return nil
}

func PublishUserCreated(context.Context, CreateUser) error {
	return nil
}

func PublishUserChanged(context.Context, CreateUser) error {
	return nil
}
`

const staffettaMessagesGraph = `{
  "schema_version": 1,
  "revision": "test",
  "nodes": [
    {"id": "message:users.create", "kind": "message", "name": "users.create", "schema_version": 1, "source_span": {"file": "users/bus.go", "start_line": 12}},
    {"id": "message:users.audit", "kind": "message", "name": "users.audit", "schema_version": 1, "source_span": {"file": "users/bus.go", "start_line": 40}},
    {"id": "event:users.changed", "kind": "event", "name": "users.changed", "schema_version": 1, "source_span": {"file": "users/bus.go", "start_line": 20}},
    {"id": "event:users.expired", "kind": "event", "name": "users.expired", "schema_version": 1, "source_span": {"file": "users/bus.go", "start_line": 50}},
    {"id": "handler:example.com/shop/users.CreateUserHandler", "kind": "handler", "name": "example.com/shop/users.CreateUserHandler", "schema_version": 1},
    {"id": "handler:example.com/shop/users.OnUserChanged", "kind": "handler", "name": "example.com/shop/users.OnUserChanged", "schema_version": 1},
    {"id": "handler:example.com/shop/users.AuditUserChanged", "kind": "handler", "name": "example.com/shop/users.AuditUserChanged", "schema_version": 1},
    {"id": "symbol:example.com/shop/users.PublishUserCreated", "kind": "symbol", "name": "example.com/shop/users.PublishUserCreated", "schema_version": 1},
    {"id": "symbol:example.com/shop/users.PublishUserChanged", "kind": "symbol", "name": "example.com/shop/users.PublishUserChanged", "schema_version": 1},
    {"id": "dto:users.CreateUser", "kind": "DTO", "name": "users.CreateUser", "schema_version": 1},
    {"id": "dto:users.UserResponse", "kind": "DTO", "name": "users.UserResponse", "schema_version": 1}
  ],
  "edges": [
    {"from": "message:users.create", "kind": "handles", "to": "handler:example.com/shop/users.CreateUserHandler", "confidence": "declared", "evidence": "users/bus.go:12 registers users.create v1"},
    {"from": "message:users.create", "kind": "accepts", "to": "dto:users.CreateUser", "confidence": "declared", "evidence": "users/bus.go:12 registers users.create v1"},
    {"from": "message:users.create", "kind": "returns", "to": "dto:users.UserResponse", "confidence": "declared", "evidence": "users/bus.go:12 registers users.create v1"},
    {"from": "symbol:example.com/shop/users.PublishUserCreated", "kind": "publishes", "to": "message:users.create", "confidence": "declared", "evidence": "users/bus.go:14 registers users.create v1"},
    {"from": "event:users.changed", "kind": "accepts", "to": "dto:users.CreateUser", "confidence": "declared", "evidence": "users/bus.go:20 registers users.changed v1"},
    {"from": "event:users.changed", "kind": "handles", "to": "handler:example.com/shop/users.OnUserChanged", "confidence": "declared", "evidence": "users/bus.go:20 registers users.changed v1"},
    {"from": "event:users.changed", "kind": "handles", "to": "handler:example.com/shop/users.AuditUserChanged", "confidence": "declared", "evidence": "users/bus.go:24 registers users.changed v1"},
    {"from": "symbol:example.com/shop/users.PublishUserChanged", "kind": "publishes", "to": "event:users.changed", "confidence": "declared", "evidence": "users/bus.go:28 registers users.changed v1"},
    {"from": "message:users.audit", "kind": "accepts", "to": "dto:users.CreateUser", "confidence": "declared", "evidence": "users/bus.go:40 registers users.audit v1"},
    {"from": "handler:example.com/shop/users.CreateUserHandler", "kind": "consumes", "to": "message:users.create", "confidence": "declared", "evidence": "worker mail reads queue commands for users.create v1"},
    {"from": "handler:example.com/shop/users.OnUserChanged", "kind": "consumes", "to": "event:users.changed", "confidence": "declared", "evidence": "worker mail reads queue events for users.changed v1"},
    {"from": "handler:example.com/shop/users.AuditUserChanged", "kind": "consumes", "to": "event:users.changed", "confidence": "declared", "evidence": "worker mail reads queue events for users.changed v1"}
  ]
}`

const staffettaHTTPRoutesGraph = `{
  "schema_version": 1,
  "nodes": [
    {"schema_version": 1, "id": "route:users.get", "kind": "route", "name": "users.get", "source": {"file": "users/routes.go", "start_line": 5, "start_column": 1, "end_line": 5, "end_column": 2}, "evidence": "declared"},
    {"schema_version": 1, "id": "handler:example.com/shop/users.GetUserHandler", "kind": "handler", "name": "example.com/shop/users.GetUserHandler", "evidence": "declared"},
    {"schema_version": 1, "id": "dto:users.CreateUser", "kind": "DTO", "name": "users.CreateUser", "evidence": "declared"}
  ],
  "edges": [
    {"from": "route:users.get", "kind": "handles", "to": "handler:example.com/shop/users.GetUserHandler", "confidence": "declared", "evidence": "users/routes.go:5 registers users.get"},
    {"from": "route:users.get", "kind": "accepts", "to": "dto:users.CreateUser", "confidence": "declared", "evidence": "users/routes.go:5 registers users.get"}
  ]
}`

func writeStaffettaFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":         staffettaFixtureGoMod,
		"users/users.go": staffettaFixtureUsers,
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

func staffettaRule(t *testing.T, report rules.Report, name string) rules.RuleResult {
	t.Helper()
	for _, result := range report.Rules {
		if result.Rule == name {
			return result
		}
	}
	t.Fatalf("rule %q not found in report: %+v", name, report.Rules)
	return rules.RuleResult{}
}

func withoutNodes(t *testing.T, graph intelligence.Graph, remove ...string) intelligence.Graph {
	t.Helper()
	dropped := stringSet(remove)
	out := intelligence.Graph{
		Nodes: make([]intelligence.Node, 0, len(graph.Nodes)),
		Edges: make([]intelligence.Edge, 0, len(graph.Edges)),
	}
	for _, node := range graph.Nodes {
		if _, ok := dropped[node.ID]; !ok {
			out.Nodes = append(out.Nodes, node)
		}
	}
	for _, edge := range graph.Edges {
		_, fromDropped := dropped[edge.From]
		_, toDropped := dropped[edge.To]
		if !fromDropped && !toDropped {
			out.Edges = append(out.Edges, edge)
		}
	}
	return out
}

// TestStaffettaMessageFlow checks the whole path from a staffetta descriptor
// graph through ingestion and Merge into MessageTopology, Impact and the
// message-handler rule.
func TestStaffettaMessageFlow(t *testing.T) {
	t.Parallel()

	dir := writeStaffettaFixture(t)
	analyzed, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if !analyzed.Complete() {
		t.Fatalf("Analyze errors: %v", analyzed.Errors)
	}
	loaded, err := ingest.Load(
		ingest.Source{Component: ingest.ComponentStaffetta, Name: "users/bus.json", Data: []byte(staffettaMessagesGraph)},
		ingest.Source{Component: ingest.ComponentHTTP, Name: "users/routes.json", Data: []byte(staffettaHTTPRoutesGraph)},
	)
	if err != nil {
		t.Fatalf("Load staffetta and http: %v", err)
	}
	if len(loaded.Errors) != 0 {
		t.Fatalf("Load errors: %v", loaded.Errors)
	}
	merged, err := ingest.Merge(analyzed.Graph, loaded.Graph)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(merged.Errors) != 0 {
		t.Fatalf("Merge errors: %v", merged.Errors)
	}
	if problems := merged.Graph.Validate(); problems != nil {
		t.Fatalf("merged graph invalid: %v", problems)
	}
	handlerID := "handler:example.com/shop/users.CreateUserHandler"
	symbolID := "symbol:example.com/shop/users.CreateUserHandler"
	linked := false
	for _, edge := range merged.Graph.Edges {
		if edge.From == handlerID && edge.Kind == intelligence.EdgeReferences && edge.To == symbolID {
			linked = true
		}
	}
	if !linked {
		t.Fatalf("Merge did not add references edge %s -> %s", handlerID, symbolID)
	}
	for id, wantName := range map[string]string{
		"symbol:example.com/shop/users.CreateUserHandler":  "CreateUserHandler",
		"symbol:example.com/shop/users.PublishUserCreated": "PublishUserCreated",
		"symbol:example.com/shop/users.PublishUserChanged": "PublishUserChanged",
	} {
		found := false
		for _, node := range merged.Graph.Nodes {
			if node.ID != id {
				continue
			}
			found = true
			if node.Name != wantName {
				t.Errorf("node %s name = %q, want short %q", id, node.Name, wantName)
			}
		}
		if !found {
			t.Errorf("merged graph missing node %s", id)
		}
	}

	snapshot := buildSnapshot(t, merged.Graph, intelligence.SnapshotMetadata{})
	index := mustIndex(t, snapshot, query.Coverage{Complete: true})

	t.Run("message topology lists publishers, handlers and consumers with evidence", func(t *testing.T) {
		topology, topoErr := index.MessageTopology(query.Options{PageSize: 20})
		if topoErr != nil {
			t.Fatalf("MessageTopology: %v", topoErr)
		}
		if !topology.Coverage.Complete || len(topology.Coverage.Reasons) != 0 {
			t.Errorf("coverage = %+v, want complete", topology.Coverage)
		}
		byID := make(map[string]query.MessageTopology, len(topology.Messages))
		for _, entry := range topology.Messages {
			byID[entry.Message.ID] = entry
		}
		checkIDs := func(label string, items []query.Item, want ...string) {
			t.Helper()
			got := stringSet(itemIDs(items))
			if len(got) != len(want) {
				t.Errorf("%s = %v, want %v", label, itemIDs(items), want)
			}
			for _, id := range want {
				if _, ok := got[id]; !ok {
					t.Errorf("%s missing %q; items = %v", label, id, itemIDs(items))
				}
			}
		}
		checkConsumes := func(label string, items []query.Item, want map[string]string) {
			t.Helper()
			got := make(map[string]string, len(items))
			for _, item := range items {
				if item.Edge == nil || item.Edge.Kind != intelligence.EdgeConsumes {
					t.Errorf("%s item %s has no consumes edge: %+v", label, item.Node.ID, item.Edge)
					continue
				}
				got[item.Node.ID] = item.Edge.Evidence
			}
			if len(got) != len(want) {
				t.Errorf("%s = %v, want %v", label, got, want)
			}
			for id, evidence := range want {
				if got[id] != evidence {
					t.Errorf("%s evidence for %s = %q, want %q", label, id, got[id], evidence)
				}
			}
		}
		createUser := byID["message:users.create"]
		checkIDs("message:users.create publishers", createUser.Publishers, "symbol:example.com/shop/users.PublishUserCreated")
		checkIDs("message:users.create handlers", createUser.Handlers, "handler:example.com/shop/users.CreateUserHandler")
		checkConsumes("message:users.create consumers", createUser.Consumers, map[string]string{
			"handler:example.com/shop/users.CreateUserHandler": "worker mail reads queue commands for users.create v1",
		})
		changed := byID["event:users.changed"]
		checkIDs("event:users.changed publishers", changed.Publishers, "symbol:example.com/shop/users.PublishUserChanged")
		checkIDs("event:users.changed handlers", changed.Handlers,
			"handler:example.com/shop/users.OnUserChanged",
			"handler:example.com/shop/users.AuditUserChanged",
		)
		checkConsumes("event:users.changed consumers", changed.Consumers, map[string]string{
			"handler:example.com/shop/users.OnUserChanged":    "worker mail reads queue events for users.changed v1",
			"handler:example.com/shop/users.AuditUserChanged": "worker mail reads queue events for users.changed v1",
		})
		audit := byID["message:users.audit"]
		checkIDs("message:users.audit handlers", audit.Handlers)
		checkIDs("message:users.audit publishers", audit.Publishers)
		checkIDs("message:users.audit consumers", audit.Consumers)
		expired := byID["event:users.expired"]
		checkIDs("event:users.expired handlers", expired.Handlers)
		checkIDs("event:users.expired consumers", expired.Consumers)
	})

	t.Run("impact from handler symbol reaches message then publisher", func(t *testing.T) {
		impact, impactErr := index.Impact(symbolID, query.Options{Depth: 6})
		if impactErr != nil {
			t.Fatalf("Impact: %v", impactErr)
		}
		got := stringSet(itemIDs(impact.Items))
		for _, want := range []string{
			"message:users.create",
			"symbol:example.com/shop/users.PublishUserCreated",
		} {
			if _, ok := got[want]; !ok {
				t.Errorf("Impact from %s missing %s; items = %v", symbolID, want, itemIDs(impact.Items))
			}
		}
		if _, ok := got["message:users.audit"]; ok {
			t.Errorf("Impact from %s reached unrelated message:users.audit; items = %v", symbolID, itemIDs(impact.Items))
		}
	})

	t.Run("impact of a message reaches its consuming handler", func(t *testing.T) {
		impact, impactErr := index.Impact("message:users.create", query.Options{Depth: 1})
		if impactErr != nil {
			t.Fatalf("Impact: %v", impactErr)
		}
		handlerReached := false
		for _, item := range impact.Items {
			if item.Node.ID != "handler:example.com/shop/users.CreateUserHandler" {
				continue
			}
			handlerReached = true
			if item.Edge == nil || item.Edge.Kind != intelligence.EdgeConsumes || item.Edge.Evidence != "worker mail reads queue commands for users.create v1" {
				t.Errorf("consuming handler edge = %+v, want the consumes edge", item.Edge)
			}
		}
		if !handlerReached {
			t.Errorf("Impact from message:users.create missing consuming handler; items = %v", itemIDs(impact.Items))
		}
	})

	t.Run("impact from message type reaches consuming handlers", func(t *testing.T) {
		impact, impactErr := index.Impact("dto:users.CreateUser", query.Options{Depth: 3})
		if impactErr != nil {
			t.Fatalf("Impact: %v", impactErr)
		}
		got := stringSet(itemIDs(impact.Items))
		for _, want := range []string{
			"handler:example.com/shop/users.CreateUserHandler",
			"handler:example.com/shop/users.OnUserChanged",
			"handler:example.com/shop/users.AuditUserChanged",
		} {
			if _, ok := got[want]; !ok {
				t.Errorf("Impact from dto:users.CreateUser missing consumer %s; items = %v", want, itemIDs(impact.Items))
			}
		}
	})

	t.Run("impact from message type reaches messages and shared http route", func(t *testing.T) {
		impact, impactErr := index.Impact("dto:users.CreateUser", query.Options{Depth: 2})
		if impactErr != nil {
			t.Fatalf("Impact: %v", impactErr)
		}
		got := stringSet(itemIDs(impact.Items))
		for _, want := range []string{
			"message:users.create",
			"event:users.changed",
			"route:users.get",
		} {
			if _, ok := got[want]; !ok {
				t.Errorf("Impact from dto:users.CreateUser missing %s; items = %v", want, itemIDs(impact.Items))
			}
		}
	})

	messageConfig, parseErr := rules.Parse([]byte(`architecture:
  rules:
    require_handler_for_messages: true
`))
	if parseErr != nil {
		t.Fatalf("rules.Parse: %v", parseErr)
	}

	t.Run("message-handler reports declared message and event without subscriber", func(t *testing.T) {
		report, checkErr := rules.Check(snapshot, messageConfig, query.Coverage{Complete: true})
		if checkErr != nil {
			t.Fatalf("Check: %v", checkErr)
		}
		result := staffettaRule(t, report, "message-handler")
		if result.Status != rules.StatusViolation {
			t.Fatalf("status = %q, want violation; reason %q", result.Status, result.Reason)
		}
		findings := make(map[string]rules.Finding, len(result.Findings))
		for _, finding := range result.Findings {
			findings[finding.Package] = finding
		}
		if len(findings) != 2 {
			t.Fatalf("findings = %+v, want message:users.audit and event:users.expired", result.Findings)
		}
		if _, ok := findings["message:users.audit"]; !ok {
			t.Errorf("findings missing message:users.audit: %+v", result.Findings)
		}
		if _, ok := findings["event:users.expired"]; !ok {
			t.Errorf("findings missing event:users.expired: %+v", result.Findings)
		}
		if !report.ShouldFail() {
			t.Error("ShouldFail = false, want true for unsuppressed findings")
		}
	})

	t.Run("message-handler counts only handles, not consumes", func(t *testing.T) {
		filtered := intelligence.Graph{
			Nodes: merged.Graph.Nodes,
			Edges: make([]intelligence.Edge, 0, len(merged.Graph.Edges)),
		}
		for _, edge := range merged.Graph.Edges {
			if edge.Kind == intelligence.EdgeHandles && edge.From == "event:users.changed" {
				continue
			}
			filtered.Edges = append(filtered.Edges, edge)
		}
		filtered = withoutNodes(t, filtered, "message:users.audit", "event:users.expired")
		consumeOnlySnapshot := buildSnapshot(t, filtered, intelligence.SnapshotMetadata{})
		report, checkErr := rules.Check(consumeOnlySnapshot, messageConfig, query.Coverage{Complete: true})
		if checkErr != nil {
			t.Fatalf("Check: %v", checkErr)
		}
		result := staffettaRule(t, report, "message-handler")
		if result.Status != rules.StatusViolation {
			t.Fatalf("status = %q, want violation when only consumes edges remain", result.Status)
		}
		if len(result.Findings) != 1 || result.Findings[0].Package != "event:users.changed" {
			t.Errorf("findings = %+v, want only event:users.changed", result.Findings)
		}
	})

	t.Run("message-handler passes when every message and event has a handler", func(t *testing.T) {
		handledGraph := withoutNodes(t, merged.Graph, "message:users.audit", "event:users.expired")
		handledSnapshot := buildSnapshot(t, handledGraph, intelligence.SnapshotMetadata{})
		report, checkErr := rules.Check(handledSnapshot, messageConfig, query.Coverage{Complete: true})
		if checkErr != nil {
			t.Fatalf("Check: %v", checkErr)
		}
		result := staffettaRule(t, report, "message-handler")
		if result.Status != rules.StatusPass {
			t.Fatalf("status = %q, reason %q, want pass", result.Status, result.Reason)
		}
		if len(result.Findings) != 0 {
			t.Errorf("findings = %+v, want none", result.Findings)
		}
		if report.ShouldFail() {
			t.Error("ShouldFail = true, want false")
		}
	})

	t.Run("event without subscribers can be suppressed with a reason", func(t *testing.T) {
		suppressedGraph := withoutNodes(t, merged.Graph, "message:users.audit")
		suppressedSnapshot := buildSnapshot(t, suppressedGraph, intelligence.SnapshotMetadata{})
		config, parseSuppressedErr := rules.Parse([]byte(`architecture:
  rules:
    require_handler_for_messages: true
  suppressions:
    - rule: message-handler
      package: "event:users.expired"
      reason: "published for another service"
`))
		if parseSuppressedErr != nil {
			t.Fatalf("rules.Parse: %v", parseSuppressedErr)
		}
		report, checkErr := rules.Check(suppressedSnapshot, config, query.Coverage{Complete: true})
		if checkErr != nil {
			t.Fatalf("Check: %v", checkErr)
		}
		result := staffettaRule(t, report, "message-handler")
		if len(result.Findings) != 1 {
			t.Fatalf("findings = %+v, want one recorded suppressed finding", result.Findings)
		}
		finding := result.Findings[0]
		if finding.Suppression == nil || finding.Suppression.Reason != "published for another service" {
			t.Errorf("finding suppression = %+v, want reason recorded", finding.Suppression)
		}
		if report.ShouldFail() {
			t.Error("ShouldFail = true, want false for a suppressed finding")
		}
		if len(report.Warnings) != 0 {
			t.Errorf("warnings = %+v, want none", report.Warnings)
		}
	})
}
