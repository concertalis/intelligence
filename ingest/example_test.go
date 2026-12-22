package ingest_test

import (
	"fmt"

	"github.com/concertalis/intelligence/ingest"
)

func ExampleLoad() {
	result, err := ingest.Load(ingest.Source{
		Component: ingest.ComponentConfig,
		Name:      "config.json",
		Data: []byte(`[
			{
				"id": "config-key:app.port",
				"kind": "config key",
				"name": "app.port",
				"schema_version": 1,
				"source_span": {
					"file": "internal/app/config.go",
					"start_line": 12,
					"start_column": 2,
					"end_line": 12,
					"end_column": 58
				}
			}
		]`),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("source errors:", len(result.Errors))
	fmt.Println("nodes:", len(result.Graph.Nodes), "edges:", len(result.Graph.Edges))
	for _, node := range result.Graph.Nodes {
		fmt.Println(node.ID, node.Kind, node.Name, node.SourceSpan.File, node.SourceSpan.StartLine)
	}
	// Output:
	// source errors: 0
	// nodes: 1 edges: 0
	// config-key:app.port config key app.port internal/app/config.go 12
}
