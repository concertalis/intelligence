package analyze_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/analyze"
)

const fixtureGoMod = `module example.com/fixture

go 1.27
`

const fixtureLib = `package lib

// Repo stores data.
type Repo struct{}

// NewRepo builds a Repo.
func NewRepo() *Repo { return &Repo{} }

// Close releases resources.
func (r *Repo) Close() {}
`

const fixtureApp = `package app

import "example.com/fixture/lib"

// Service uses the repository.
type Service struct {
	Repo *lib.Repo
}

// NewService builds a Service.
func NewService(repo *lib.Repo) *Service { return &Service{Repo: repo} }

const Version = "1.0.0"
`

func writeFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":     fixtureGoMod,
		"lib/lib.go": fixtureLib,
		"app/app.go": fixtureApp,
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func findNode(graph intelligence.Graph, id string) (intelligence.Node, bool) {
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node, true
		}
	}
	return intelligence.Node{}, false
}

func findEdge(graph intelligence.Graph, from string, kind intelligence.EdgeKind, to string) (intelligence.Edge, bool) {
	for _, edge := range graph.Edges {
		if edge.From == from && edge.Kind == kind && edge.To == to {
			return edge, true
		}
	}
	return intelligence.Edge{}, false
}

func TestAnalyzeGoPackages(t *testing.T) {
	t.Parallel()

	dir := writeFixture(t)
	result, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if !result.Complete() {
		t.Fatalf("Analyze reported errors: %v", result.Errors)
	}
	if problems := result.Graph.Validate(); problems != nil {
		t.Fatalf("graph does not validate: %v", problems)
	}

	appPkgID := "package:example.com/fixture/app"
	appPkg, ok := findNode(result.Graph, appPkgID)
	if !ok {
		t.Fatalf("missing package node %s", appPkgID)
	}
	if appPkg.Kind != intelligence.NodePackage {
		t.Errorf("app package kind = %s, want %s", appPkg.Kind, intelligence.NodePackage)
	}
	if appPkg.SourceSpan.File != "app/app.go" || appPkg.SourceSpan.StartLine == 0 {
		t.Errorf("app package span = %+v, want app/app.go with a line", appPkg.SourceSpan)
	}
	if err := appPkg.SourceSpan.Validate(); err != nil {
		t.Errorf("app package span invalid: %v", err)
	}

	symbolID := "symbol:example.com/fixture/app.NewService"
	symbol, ok := findNode(result.Graph, symbolID)
	if !ok {
		t.Fatalf("missing symbol node %s", symbolID)
	}
	if symbol.Kind != intelligence.NodeSymbol || symbol.Name != "NewService" {
		t.Errorf("symbol = %+v, want NewService symbol", symbol)
	}
	if symbol.SourceSpan.File != "app/app.go" || symbol.SourceSpan.StartLine == 0 {
		t.Errorf("symbol span = %+v, want app/app.go with a line", symbol.SourceSpan)
	}
	if err := symbol.SourceSpan.Validate(); err != nil {
		t.Errorf("symbol span invalid: %v", err)
	}
	if symbol.SchemaVersion != intelligence.SchemaVersion() {
		t.Errorf("symbol schema version = %v, want %v", symbol.SchemaVersion, intelligence.SchemaVersion())
	}

	typeID := "type:example.com/fixture/app.Service"
	typeNode, ok := findNode(result.Graph, typeID)
	if !ok {
		t.Fatalf("missing type node %s", typeID)
	}
	if typeNode.Kind != intelligence.NodeType || typeNode.SourceSpan.File != "app/app.go" {
		t.Errorf("type node = %+v, want Service type in app/app.go", typeNode)
	}

	libPkgID := "package:example.com/fixture/lib"
	if _, found := findNode(result.Graph, libPkgID); !found {
		t.Fatalf("missing imported package node %s", libPkgID)
	}
	importEdge, found := findEdge(result.Graph, appPkgID, intelligence.EdgeImports, libPkgID)
	if !found {
		t.Fatalf("missing imports edge %s -> %s", appPkgID, libPkgID)
	}
	if importEdge.Confidence != intelligence.VerifiedStatic {
		t.Errorf("import edge confidence = %v, want verified static", importEdge.Confidence)
	}
	if !strings.HasPrefix(importEdge.Evidence, "app/app.go:") {
		t.Errorf("import evidence = %q, want app/app.go:<line>", importEdge.Evidence)
	}

	declaresEdge, found := findEdge(result.Graph, appPkgID, intelligence.EdgeDeclares, symbolID)
	if !found {
		t.Fatalf("missing declares edge %s -> %s", appPkgID, symbolID)
	}
	if !strings.HasPrefix(declaresEdge.Evidence, "app/app.go:") {
		t.Errorf("declares evidence = %q, want app/app.go:<line>", declaresEdge.Evidence)
	}

	libMethodID := "symbol:example.com/fixture/lib.Repo.Close"
	libMethod, found := findNode(result.Graph, libMethodID)
	if !found {
		t.Fatalf("missing method symbol %s", libMethodID)
	}
	if libMethod.SourceSpan.File != "lib/lib.go" || libMethod.SourceSpan.StartLine == 0 {
		t.Errorf("method span = %+v, want lib/lib.go with a line", libMethod.SourceSpan)
	}

	constID := "symbol:example.com/fixture/app.Version"
	if _, found := findNode(result.Graph, constID); !found {
		t.Fatalf("missing constant symbol %s", constID)
	}
}

func TestAnalyzeDeterministic(t *testing.T) {
	t.Parallel()

	dir := writeFixture(t)
	first, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		t.Fatalf("Analyze first: %v", err)
	}
	second, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		t.Fatalf("Analyze second: %v", err)
	}
	firstJSON, err := json.Marshal(first.Graph)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	secondJSON, err := json.Marshal(second.Graph)
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Errorf("analysis is not deterministic:\n%s\n---\n%s", firstJSON, secondJSON)
	}
}

func TestAnalyzeMissingPackageIsReported(t *testing.T) {
	t.Parallel()

	dir := writeFixture(t)
	result, err := analyze.Analyze(analyze.Request{
		Dir:      dir,
		Patterns: []string{"./...", "example.com/fixture/missing"},
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if result.Complete() {
		t.Fatal("Analyze missing package: got no errors")
	}
	if len(result.Errors) == 0 {
		t.Fatal("Analyze missing package: Errors is empty")
	}
	found := false
	for _, analyzeErr := range result.Errors {
		if !strings.Contains(analyzeErr.Error(), "example.com/fixture/missing") {
			continue
		}
		found = true
		var pkgErr *analyze.PackageError
		if !errors.As(analyzeErr, &pkgErr) {
			t.Errorf("error %T is not *analyze.PackageError: %v", analyzeErr, analyzeErr)
			continue
		}
		if pkgErr.Package != "example.com/fixture/missing" {
			t.Errorf("PackageError.Package = %q, want example.com/fixture/missing", pkgErr.Package)
		}
	}
	if !found {
		t.Errorf("no error names the missing package: %v", result.Errors)
	}
	if _, ok := findNode(result.Graph, "package:example.com/fixture/app"); !ok {
		t.Error("partial analysis dropped the loaded app package")
	}
	if _, ok := findNode(result.Graph, "package:example.com/fixture/missing"); ok {
		t.Error("partial analysis invented a node for the missing package")
	}
}
