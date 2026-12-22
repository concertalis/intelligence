package rules_test

import (
	"fmt"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
	"github.com/concertalis/intelligence/rules"
)

func ExampleCheck() {
	config, err := rules.Parse([]byte(`
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: [application]
    application:
      packages: ["example.com/app/internal/app/..."]
      may_depend_on: [domain]
    domain:
      packages: ["example.com/app/internal/domain/..."]
      may_depend_on: []
  rules:
    forbid_global_services: true
`))
	if err != nil {
		fmt.Println(err)
		return
	}

	span := contracts.SourceSpan{
		File:        "internal/package.go",
		StartLine:   1,
		StartColumn: 1,
		EndLine:     1,
		EndColumn:   1,
	}
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "package:example.com/app/internal/http", Kind: intelligence.NodePackage, Name: "http", SourceSpan: span},
			{ID: "package:example.com/app/internal/app", Kind: intelligence.NodePackage, Name: "app", SourceSpan: span},
			{ID: "package:example.com/app/internal/domain", Kind: intelligence.NodePackage, Name: "domain", SourceSpan: span},
		},
		Edges: []intelligence.Edge{
			{
				From:       "package:example.com/app/internal/http",
				Kind:       intelligence.EdgeImports,
				To:         "package:example.com/app/internal/app",
				Confidence: intelligence.Declared,
				Evidence:   `internal/http/handler.go:4 imports "example.com/app/internal/app"`,
			},
			{
				From:       "package:example.com/app/internal/http",
				Kind:       intelligence.EdgeImports,
				To:         "package:example.com/app/internal/domain",
				Confidence: intelligence.Declared,
				Evidence:   `internal/http/handler.go:7 imports "example.com/app/internal/domain"`,
			},
		},
	}
	snapshot, err := intelligence.BuildSnapshot(graph, intelligence.SnapshotMetadata{
		GOOS:   "linux",
		GOARCH: "amd64",
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	report, err := rules.Check(snapshot, config, query.Coverage{Complete: true})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, result := range report.Rules {
		fmt.Println(result.Rule, result.Status)
		if result.Reason != "" {
			fmt.Println("  reason:", result.Reason)
		}
		for _, finding := range result.Findings {
			fmt.Println("  finding:", finding.Package)
			for _, evidence := range finding.Evidence {
				fmt.Println("  evidence:", evidence)
			}
		}
	}
	fmt.Println("should fail:", report.ShouldFail())
	// Output:
	// layer-dependency violation
	//   finding: example.com/app/internal/http
	//   evidence: internal/http/handler.go:7 imports "example.com/app/internal/domain"
	// global-service unknown
	//   reason: the graph does not separate package variables from constants, so global services cannot be proven
	// should fail: true
}
