package intelligence_test

import (
	"fmt"

	"github.com/concertalis/intelligence"
)

func ExampleGraph_Validate() {
	valid := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "package:example.com/app", Kind: intelligence.NodePackage, Name: "app"},
			{ID: "service:example.com/app.Service", Kind: intelligence.NodeService, Name: "Service"},
		},
		Edges: []intelligence.Edge{{
			From:       "package:example.com/app",
			Kind:       intelligence.EdgeDeclares,
			To:         "service:example.com/app.Service",
			Confidence: intelligence.VerifiedStatic,
			Evidence:   "app/service.go:3 declares service Service",
		}},
	}
	fmt.Println(valid.Validate() == nil)

	invalid := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "service:example.com/app.Service", Kind: intelligence.NodeService, Name: "Service"},
		},
		Edges: []intelligence.Edge{{
			From:       "package:example.com/app",
			Kind:       intelligence.EdgeDeclares,
			To:         "service:example.com/app.Service",
			Confidence: intelligence.VerifiedStatic,
			Evidence:   "app/service.go:3 declares service Service",
		}},
	}
	fmt.Println(invalid.Validate())
	// Output:
	// true
	// 1 graph problems:
	//   missing endpoint: package:example.com/app -> service:example.com/app.Service: no node package:example.com/app
}

func ExampleBuildSnapshot() {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "config-key:database.password", Kind: intelligence.NodeConfigKey, Name: "database.password"},
			{ID: "service:example.com/app.UserService", Kind: intelligence.NodeService, Name: "UserService"},
		},
		Edges: []intelligence.Edge{{
			From:       "service:example.com/app.UserService",
			Kind:       intelligence.EdgeReferences,
			To:         "config-key:database.password",
			Confidence: intelligence.Declared,
			Evidence:   "internal/app/service.go:12 loads password=super-secret-value",
		}},
	}
	snapshot, err := intelligence.BuildSnapshot(graph, intelligence.SnapshotMetadata{
		GOOS:   "linux",
		GOARCH: "amd64",
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(snapshot.Metadata.GOOS, snapshot.Metadata.GOARCH)
	fmt.Println(snapshot.Hash)
	for _, node := range snapshot.Graph.Nodes {
		fmt.Println("node", node.ID, node.Kind, node.Name)
	}
	for _, edge := range snapshot.Graph.Edges {
		fmt.Println("edge", edge.From, edge.Kind, edge.To, edge.Confidence, edge.Evidence)
	}
	// Output:
	// linux amd64
	// sha256:99c6c2bb162fd8f725eec47ad9c4fddd74d7de65b9da226033d41a3eba9b253c
	// node config-key:database.password config key database.password
	// node service:example.com/app.UserService service UserService
	// edge service:example.com/app.UserService references config-key:database.password declared internal/app/service.go:12 loads password=[REDACTED]
}

func ExampleSchema() {
	schema := intelligence.Schema()
	fmt.Println("schema version", schema.SchemaVersion.Major)
	fmt.Println("node kinds", len(schema.NodeKinds))
	fmt.Println("edge kinds", len(schema.EdgeKinds))
	fmt.Println("confidences", len(schema.ConfidenceCategories))
	fmt.Println("problems", len(schema.ProblemKinds))
	for _, entry := range schema.NodeKinds {
		if entry.Kind == intelligence.NodeConfigKey || entry.Kind == intelligence.NodeDTO {
			fmt.Println(entry.Kind, entry.IDPrefix)
		}
	}
	// Output:
	// schema version 1
	// node kinds 26
	// edge kinds 20
	// confidences 5
	// problems 5
	// config key config-key
	// DTO dto
}

func ExampleParseNodeKind() {
	kind, err := intelligence.ParseNodeKind("config key")
	fmt.Println(kind, kind.IDPrefix(), err == nil)
	_, err = intelligence.ParseNodeKind("svc")
	fmt.Println(err)
	// Output:
	// config key config-key true
	// intelligence: node.kind: unknown node kind "svc"
}

func ExampleNodeKind_IDPrefix() {
	for _, kind := range []intelligence.NodeKind{
		intelligence.NodeService,
		intelligence.NodeConfigKey,
		intelligence.NodeDTO,
		intelligence.NodeExternalResource,
	} {
		fmt.Printf("%s -> %s:\n", kind, kind.IDPrefix())
	}
	// Output:
	// service -> service:
	// config key -> config-key:
	// DTO -> dto:
	// external resource -> external-resource:
}
