package query_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
)

func TestMessageTopology(t *testing.T) {
	pubE1a := graphEdge("publisher:p0", intelligence.EdgePublishes, "event:e1", "p0 publishes e1")
	pubE1b := graphEdge("publisher:p1", intelligence.EdgePublishes, "event:e1", "p1 publishes e1")
	handleE1a := graphEdge("handler:h1", intelligence.EdgeHandles, "event:e1", "h1 handles e1")
	handleE1b := graphEdge("handler:h2", intelligence.EdgeHandles, "event:e1", "h2 handles e1")
	consumeE1a := graphEdge("event:e1", intelligence.EdgeConsumes, "consumer:c1", "c1 consumes e1")
	consumeE1b := graphEdge("event:e1", intelligence.EdgeConsumes, "consumer:c2", "c2 consumes e1")
	pubM1 := graphEdge("publisher:p2", intelligence.EdgePublishes, "message:m1", "p2 publishes m1")
	handleM1 := graphEdge("message:m1", intelligence.EdgeHandles, "handler:h2", "h2 handles m1")
	consumeM1 := graphEdge("consumer:c1", intelligence.EdgeConsumes, "message:m1", "c1 consumes m1")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("event:e1", intelligence.NodeEvent),
			graphNode("message:m1", intelligence.NodeMessage),
			graphNode("publisher:p0", intelligence.NodeRepository),
			graphNode("publisher:p1", intelligence.NodeRepository),
			graphNode("publisher:p2", intelligence.NodeRepository),
			graphNode("handler:h1", intelligence.NodeHandler),
			graphNode("handler:h2", intelligence.NodeHandler),
			graphNode("consumer:c1", intelligence.NodeRepository),
			graphNode("consumer:c2", intelligence.NodeRepository),
		},
		Edges: []intelligence.Edge{
			pubE1a, pubE1b, handleE1a, handleE1b, consumeE1a, consumeE1b,
			pubM1, handleM1, consumeM1,
		},
	}
	coverage := query.Coverage{Complete: false, Reasons: []string{"staffetta message metadata is partial"}}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), coverage)

	t.Run("one page lists every message", func(t *testing.T) {
		result, err := index.MessageTopology(query.Options{})
		if err != nil {
			t.Fatalf("MessageTopology: %v", err)
		}
		if len(result.Messages) != 2 {
			t.Fatalf("got %d messages, want 2", len(result.Messages))
		}
		e1 := result.Messages[0]
		if e1.Message.ID != "event:e1" || e1.Message.Kind != intelligence.NodeEvent {
			t.Fatalf("first message = %+v, want event:e1", e1.Message)
		}
		if got, want := itemIDs(e1.Publishers), []string{"publisher:p0", "publisher:p1"}; !reflect.DeepEqual(got, want) {
			t.Errorf("e1 Publishers = %v, want %v", got, want)
		}
		if got, want := itemIDs(e1.Handlers), []string{"handler:h1", "handler:h2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("e1 Handlers = %v, want %v", got, want)
		}
		if got, want := itemIDs(e1.Consumers), []string{"consumer:c1", "consumer:c2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("e1 Consumers = %v, want %v", got, want)
		}
		checkItemEdge(t, e1.Publishers[0], &pubE1a)
		checkItemEdge(t, e1.Publishers[1], &pubE1b)
		checkItemEdge(t, e1.Handlers[0], &handleE1a)
		checkItemEdge(t, e1.Handlers[1], &handleE1b)
		checkItemEdge(t, e1.Consumers[0], &consumeE1a)
		checkItemEdge(t, e1.Consumers[1], &consumeE1b)
		for _, item := range append(append([]query.Item{}, e1.Publishers...), append(e1.Handlers, e1.Consumers...)...) {
			if item.Distance != 1 {
				t.Errorf("e1 participant %s distance = %d, want 1", item.Node.ID, item.Distance)
			}
		}

		m1 := result.Messages[1]
		if m1.Message.ID != "message:m1" || m1.Message.Kind != intelligence.NodeMessage {
			t.Fatalf("second message = %+v, want message:m1", m1.Message)
		}
		if got, want := itemIDs(m1.Publishers), []string{"publisher:p2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("m1 Publishers = %v, want %v", got, want)
		}
		if got, want := itemIDs(m1.Handlers), []string{"handler:h2"}; !reflect.DeepEqual(got, want) {
			t.Errorf("m1 Handlers = %v, want %v", got, want)
		}
		if got, want := itemIDs(m1.Consumers), []string{"consumer:c1"}; !reflect.DeepEqual(got, want) {
			t.Errorf("m1 Consumers = %v, want %v", got, want)
		}
		checkItemEdge(t, m1.Publishers[0], &pubM1)
		checkItemEdge(t, m1.Handlers[0], &handleM1)
		checkItemEdge(t, m1.Consumers[0], &consumeM1)
		if result.Truncated || result.TruncatedByDepth || result.TruncatedBySize || result.NextCursor != "" {
			t.Errorf("single page flags = %+v, want none", result.Page)
		}
		checkCoverage(t, "MessageTopology", result.Coverage, coverage)
	})

	t.Run("pages are ordered and paged by message ID", func(t *testing.T) {
		first, err := index.MessageTopology(query.Options{PageSize: 1})
		if err != nil {
			t.Fatalf("first page: %v", err)
		}
		if len(first.Messages) != 1 || first.Messages[0].Message.ID != "event:e1" {
			t.Fatalf("first page messages = %+v, want only event:e1", first.Messages)
		}
		if first.NextCursor == "" || !first.TruncatedBySize || !first.Truncated {
			t.Errorf("first page NextCursor=%q TruncatedBySize=%v Truncated=%v, want cursor and true flags",
				first.NextCursor, first.TruncatedBySize, first.Truncated)
		}
		second, err := index.MessageTopology(query.Options{PageSize: 1, Cursor: first.NextCursor})
		if err != nil {
			t.Fatalf("second page: %v", err)
		}
		if len(second.Messages) != 1 || second.Messages[0].Message.ID != "message:m1" {
			t.Fatalf("second page messages = %+v, want only message:m1", second.Messages)
		}
		if second.NextCursor != "" || second.Truncated || second.TruncatedBySize {
			t.Errorf("second page flags = %+v, want no cursor or truncation", second.Page)
		}
	})

	t.Run("bad options", func(t *testing.T) {
		if _, err := index.MessageTopology(query.Options{Depth: -1}); err == nil {
			t.Error("MessageTopology accepted a negative depth")
		}
		if _, err := index.MessageTopology(query.Options{PageSize: query.MaxPageSize + 1}); err == nil {
			t.Error("MessageTopology accepted a page size over the maximum")
		}
	})
}

func TestMessageTopologyEmptyStaffettaGraph(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			graphNode("component:staffetta", intelligence.NodeComponent),
			graphNode("package:github.com/concertalis/staffetta", intelligence.NodePackage),
			graphNode("service:staffetta.dispatcher", intelligence.NodeService),
		},
		Edges: []intelligence.Edge{
			graphEdge("package:github.com/concertalis/staffetta", intelligence.EdgeDeclares, "component:staffetta", "staffetta/component.go:3 declares staffetta"),
			graphEdge("package:github.com/concertalis/staffetta", intelligence.EdgeDeclares, "service:staffetta.dispatcher", "staffetta/dispatch.go:3 declares dispatcher"),
		},
	}
	coverage := query.Coverage{
		Complete: false,
		Reasons:  []string{"staffetta descriptors do not export messages or events yet"},
	}
	index := mustIndex(t, buildSnapshot(t, graph, intelligence.SnapshotMetadata{}), coverage)

	result, err := index.MessageTopology(query.Options{PageSize: 10})
	if err != nil {
		t.Fatalf("MessageTopology empty graph: %v", err)
	}
	if len(result.Messages) != 0 {
		t.Fatalf("messages = %+v, want none", result.Messages)
	}
	if result.NextCursor != "" || result.Truncated || result.TruncatedByDepth || result.TruncatedBySize {
		t.Errorf("flags = %+v, want no cursor or truncation", result.Page)
	}
	checkCoverage(t, "MessageTopology empty", result.Coverage, coverage)
	if len(result.Coverage.Reasons) != 1 || !strings.Contains(result.Coverage.Reasons[0], "messages") {
		t.Errorf("coverage gap = %q, want the missing messages named", result.Coverage.Reasons)
	}
}
