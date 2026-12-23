package query_test

import (
	"fmt"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
)

func exampleNode(id string, kind intelligence.NodeKind, name string) intelligence.Node {
	return intelligence.Node{ID: id, Kind: kind, Name: name}
}

func exampleEdge(from string, kind intelligence.EdgeKind, to, evidence string) intelligence.Edge {
	return intelligence.Edge{
		From:       from,
		Kind:       kind,
		To:         to,
		Confidence: intelligence.Declared,
		Evidence:   evidence,
	}
}

func exampleSnapshot(graph intelligence.Graph) intelligence.Snapshot {
	snapshot, err := intelligence.BuildSnapshot(graph, intelligence.SnapshotMetadata{
		GOOS:   "linux",
		GOARCH: "amd64",
	})
	if err != nil {
		panic(err)
	}
	return snapshot
}

func ExampleIndex_Impact() {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			exampleNode("config-key:db.host", intelligence.NodeConfigKey, "db.host"),
			exampleNode("service:app.UserService", intelligence.NodeService, "UserService"),
			exampleNode("binding:user", intelligence.NodeBinding, "user"),
			exampleNode("constructor:app.NewUser", intelligence.NodeConstructor, "NewUser"),
			exampleNode("handler:users", intelligence.NodeHandler, "users"),
		},
		Edges: []intelligence.Edge{
			exampleEdge("service:app.UserService", intelligence.EdgeReferences, "config-key:db.host", "internal/app/service.go:12 loads db.host"),
			exampleEdge("binding:user", intelligence.EdgeBinds, "service:app.UserService", "internal/app/bindings.go:8 selects UserService"),
			exampleEdge("constructor:app.NewUser", intelligence.EdgeReturns, "service:app.UserService", "internal/app/service.go:20 returns UserService"),
			exampleEdge("handler:users", intelligence.EdgeInjects, "service:app.UserService", "internal/http/users.go:14 injects UserService"),
		},
	}
	index, err := query.New(exampleSnapshot(graph), query.Coverage{Complete: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	result, err := index.Impact("config-key:db.host", query.Options{Depth: 2})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, item := range result.Items {
		fmt.Printf("distance %d: %s via %s %s -> %s (%s)\n",
			item.Distance, item.Node.ID, item.Edge.Kind, item.Edge.From, item.Edge.To, item.Edge.Evidence)
	}
	fmt.Println("truncated:", result.Truncated)
	// Output:
	// distance 1: service:app.UserService via references service:app.UserService -> config-key:db.host (internal/app/service.go:12 loads db.host)
	// distance 2: binding:user via binds binding:user -> service:app.UserService (internal/app/bindings.go:8 selects UserService)
	// distance 2: constructor:app.NewUser via returns constructor:app.NewUser -> service:app.UserService (internal/app/service.go:20 returns UserService)
	// distance 2: handler:users via injects handler:users -> service:app.UserService (internal/http/users.go:14 injects UserService)
	// truncated: false
}

func ExampleIndex_RouteTrace() {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			exampleNode("route:users.create", intelligence.NodeRoute, "users.create"),
			exampleNode("handler:example.com/app/internal/http.CreateUser", intelligence.NodeHandler, "CreateUser"),
			exampleNode("symbol:example.com/app/internal/http.CreateUser", intelligence.NodeSymbol, "CreateUser"),
			exampleNode("package:example.com/app/internal/http", intelligence.NodePackage, "http"),
			exampleNode("dto:users.createUserRequest", intelligence.NodeDTO, "createUserRequest"),
			exampleNode("dto:users.userResponse", intelligence.NodeDTO, "userResponse"),
			exampleNode("permission:users.write", intelligence.NodePermission, "users.write"),
		},
		Edges: []intelligence.Edge{
			exampleEdge("package:example.com/app/internal/http", intelligence.EdgeDeclares, "route:users.create", "internal/http/routes.go:12 declares route:users.create"),
			exampleEdge("route:users.create", intelligence.EdgeHandles, "handler:example.com/app/internal/http.CreateUser", "internal/http/routes.go:12 registers users.create"),
			exampleEdge("handler:example.com/app/internal/http.CreateUser", intelligence.EdgeReferences, "symbol:example.com/app/internal/http.CreateUser", "ingest links handler:example.com/app/internal/http.CreateUser to symbol:example.com/app/internal/http.CreateUser"),
			exampleEdge("package:example.com/app/internal/http", intelligence.EdgeDeclares, "symbol:example.com/app/internal/http.CreateUser", "internal/http/handler.go:8 declares CreateUser"),
			exampleEdge("route:users.create", intelligence.EdgeAccepts, "dto:users.createUserRequest", "internal/http/routes.go:12 registers users.create"),
			exampleEdge("route:users.create", intelligence.EdgeReturns, "dto:users.userResponse", "internal/http/routes.go:12 registers users.create"),
			exampleEdge("route:users.create", intelligence.EdgeAuthorizes, "permission:users.write", "internal/http/routes.go:12 registers users.create"),
		},
	}
	index, err := query.New(exampleSnapshot(graph), query.Coverage{Complete: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	result, err := index.RouteTrace("route:users.create", query.Options{Depth: 3})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, item := range result.Items {
		if item.Edge == nil {
			fmt.Printf("distance %d: %s\n", item.Distance, item.Node.ID)
			continue
		}
		fmt.Printf("distance %d: %s via %s %s -> %s\n",
			item.Distance, item.Node.ID, item.Edge.Kind, item.Edge.From, item.Edge.To)
	}
	fmt.Println("coverage complete:", result.Coverage.Complete)
	for _, reason := range result.Coverage.Reasons {
		fmt.Println("missing:", reason)
	}
	// Output:
	// distance 0: route:users.create
	// distance 1: dto:users.createUserRequest via accepts route:users.create -> dto:users.createUserRequest
	// distance 1: dto:users.userResponse via returns route:users.create -> dto:users.userResponse
	// distance 1: handler:example.com/app/internal/http.CreateUser via handles route:users.create -> handler:example.com/app/internal/http.CreateUser
	// distance 1: package:example.com/app/internal/http via declares package:example.com/app/internal/http -> route:users.create
	// distance 1: permission:users.write via authorizes route:users.create -> permission:users.write
	// distance 2: symbol:example.com/app/internal/http.CreateUser via references handler:example.com/app/internal/http.CreateUser -> symbol:example.com/app/internal/http.CreateUser
	// coverage complete: true
}

func ExampleIndex_MessageTopology() {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			exampleNode("message:users.create", intelligence.NodeMessage, "users.create"),
			exampleNode("handler:example.com/shop/users.CreateUser", intelligence.NodeHandler, "example.com/shop/users.CreateUser"),
			exampleNode("handler:example.com/shop/users.NotifyUserCreated", intelligence.NodeHandler, "example.com/shop/users.NotifyUserCreated"),
			exampleNode("symbol:example.com/shop/users.PublishUserCreated", intelligence.NodeSymbol, "PublishUserCreated"),
			exampleNode("dto:users.CreateUser", intelligence.NodeDTO, "users.CreateUser"),
		},
		Edges: []intelligence.Edge{
			exampleEdge("message:users.create", intelligence.EdgeHandles, "handler:example.com/shop/users.CreateUser", "users/bus.go:12 registers users.create v1"),
			exampleEdge("message:users.create", intelligence.EdgeAccepts, "dto:users.CreateUser", "users/bus.go:12 registers users.create v1"),
			exampleEdge("handler:example.com/shop/users.NotifyUserCreated", intelligence.EdgeConsumes, "message:users.create", "worker mail reads queue emails for users.create v1"),
			exampleEdge("symbol:example.com/shop/users.PublishUserCreated", intelligence.EdgePublishes, "message:users.create", "users/bus.go:14 registers users.create v1"),
		},
	}
	index, err := query.New(exampleSnapshot(graph), query.Coverage{Complete: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	topology, err := index.MessageTopology(query.Options{})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, entry := range topology.Messages {
		fmt.Println("message:", entry.Message.ID)
		for _, item := range entry.Publishers {
			fmt.Println("publisher:", item.Node.ID)
		}
		for _, item := range entry.Handlers {
			fmt.Println("handler:", item.Node.ID)
		}
		for _, item := range entry.Consumers {
			fmt.Println("consumer:", item.Node.ID, item.Edge.Evidence)
		}
	}
	// Output:
	// message: message:users.create
	// publisher: symbol:example.com/shop/users.PublishUserCreated
	// handler: handler:example.com/shop/users.CreateUser
	// consumer: handler:example.com/shop/users.NotifyUserCreated worker mail reads queue emails for users.create v1
}

func ExampleIndex_AffectedTests() {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			exampleNode("package:example.com/app", intelligence.NodePackage, "app"),
			exampleNode("symbol:example.com/app.Service", intelligence.NodeSymbol, "Service"),
			exampleNode("test:example.com/app.TestService", intelligence.NodeTest, "TestService"),
			exampleNode("package:example.com/lib", intelligence.NodePackage, "lib"),
			exampleNode("test:example.com/lib.TestLib", intelligence.NodeTest, "TestLib"),
		},
		Edges: []intelligence.Edge{
			exampleEdge("package:example.com/app", intelligence.EdgeDeclares, "symbol:example.com/app.Service", "app/service.go:8 declares Service"),
			exampleEdge("package:example.com/app", intelligence.EdgeDeclares, "test:example.com/app.TestService", "app/service_test.go:12 declares TestService"),
			exampleEdge("package:example.com/lib", intelligence.EdgeImports, "package:example.com/app", "lib/lib.go:4 imports example.com/app"),
			exampleEdge("package:example.com/lib", intelligence.EdgeDeclares, "test:example.com/lib.TestLib", "lib/lib_test.go:9 declares TestLib"),
		},
	}
	snapshot := exampleSnapshot(graph)

	complete, err := query.New(snapshot, query.Coverage{Complete: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	exhaustive, err := complete.AffectedTests("symbol:example.com/app.Service", query.Options{Depth: 3})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("complete coverage selection:", exhaustive.Selection)
	for _, item := range exhaustive.Tests {
		fmt.Printf("test distance %d: %s (%s)\n", item.Distance, item.Node.ID, item.Edge.Evidence)
	}

	partial, err := query.New(snapshot, query.Coverage{Complete: false, Reasons: []string{"one package did not load"}})
	if err != nil {
		fmt.Println(err)
		return
	}
	candidate, err := partial.AffectedTests("symbol:example.com/app.Service", query.Options{Depth: 3})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("incomplete coverage selection:", candidate.Selection)
	for _, item := range candidate.Tests {
		fmt.Printf("test distance %d: %s (%s)\n", item.Distance, item.Node.ID, item.Edge.Evidence)
	}
	// Output:
	// complete coverage selection: exhaustive
	// test distance 2: test:example.com/app.TestService (app/service_test.go:12 declares TestService)
	// test distance 3: test:example.com/lib.TestLib (lib/lib_test.go:9 declares TestLib)
	// incomplete coverage selection: candidate
	// test distance 2: test:example.com/app.TestService (app/service_test.go:12 declares TestService)
	// test distance 3: test:example.com/lib.TestLib (lib/lib_test.go:9 declares TestLib)
}
