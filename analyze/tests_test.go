package analyze_test

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/analyze"
)

const fixtureExtra = `package extra

func Helper() {}
`

const fixtureInternalKindsTest = `package app

import (
	"testing"

	_ "example.com/fixture/lib"
)

func TestInternal(t *testing.T) {}

func BenchmarkInternal(b *testing.B) {}

func FuzzInternal(f *testing.F) {}

func ExampleService() {}

func TestMain(m *testing.M) {}

func helper() {}

type helperType struct{}
`

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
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

func mustMarshalGraph(t *testing.T, graph intelligence.Graph) []byte {
	t.Helper()
	data, err := json.Marshal(graph)
	if err != nil {
		t.Fatalf("marshal graph: %v", err)
	}
	return data
}

func TestAnalyzeTestsDisabledMatchesBaseline(t *testing.T) {
	t.Parallel()

	baselineDir := writeFixture(t)
	dir := writeFiles(t, map[string]string{
		"go.mod":     fixtureGoMod,
		"lib/lib.go": fixtureLib,
		"app/app.go": fixtureApp,
		"app/app_test.go": `package app

import (
	"testing"

	"example.com/fixture/lib"
)

func TestInternal(t *testing.T) { _ = lib.NewRepo() }
`,
		"app/external_test.go": `package app_test

import (
	"testing"

	"example.com/fixture/app"
)

func TestExternal(t *testing.T) { _ = app.Version }
`,
	})

	baseline, err := analyze.Analyze(analyze.Request{Dir: baselineDir})
	if err != nil {
		t.Fatalf("Analyze baseline: %v", err)
	}
	withTestFiles, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		t.Fatalf("Analyze with test files: %v", err)
	}
	explicitFalse, err := analyze.Analyze(analyze.Request{Dir: dir, Tests: false})
	if err != nil {
		t.Fatalf("Analyze with Tests false: %v", err)
	}

	baselineJSON := mustMarshalGraph(t, baseline.Graph)
	if got := mustMarshalGraph(t, withTestFiles.Graph); !bytes.Equal(got, baselineJSON) {
		t.Errorf("default request output changed with test files present:\n%s\n---\n%s", got, baselineJSON)
	}
	if got := mustMarshalGraph(t, explicitFalse.Graph); !bytes.Equal(got, baselineJSON) {
		t.Errorf("Tests=false output changed:\n%s\n---\n%s", got, baselineJSON)
	}
	for _, node := range explicitFalse.Graph.Nodes {
		if node.Kind == intelligence.NodeTest {
			t.Errorf("Tests=false emitted test node %s", node.ID)
		}
	}
	appPkgID := "package:example.com/fixture/app"
	appPkg, ok := findNode(explicitFalse.Graph, appPkgID)
	if !ok {
		t.Fatalf("missing package node %s", appPkgID)
	}
	if appPkg.SourceSpan.File != "app/app.go" {
		t.Errorf("app package span = %+v, want app/app.go", appPkg.SourceSpan)
	}
	for _, id := range []string{
		"symbol:example.com/fixture/app.NewService",
		"symbol:example.com/fixture/app.Version",
		"type:example.com/fixture/app.Service",
	} {
		if _, found := findNode(explicitFalse.Graph, id); !found {
			t.Errorf("missing baseline node %s", id)
		}
	}
	if _, found := findEdge(explicitFalse.Graph, appPkgID, intelligence.EdgeImports, "package:example.com/fixture/lib"); !found {
		t.Error("missing baseline app imports lib edge")
	}
}

func TestAnalyzeTestsEmitsInternalTestKinds(t *testing.T) {
	t.Parallel()

	dir := writeFiles(t, map[string]string{
		"go.mod":               fixtureGoMod,
		"lib/lib.go":           fixtureLib,
		"app/app.go":           fixtureApp,
		"app/internal_test.go": fixtureInternalKindsTest,
	})
	result, err := analyze.Analyze(analyze.Request{Dir: dir, Tests: true})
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
	names := []string{"TestInternal", "BenchmarkInternal", "FuzzInternal", "ExampleService"}
	for _, name := range names {
		id := "test:example.com/fixture/app." + name
		node, found := findNode(result.Graph, id)
		if !found {
			t.Errorf("missing test node %s", id)
			continue
		}
		if node.Kind != intelligence.NodeTest || node.Name != name {
			t.Errorf("test node %s = %+v, want test node named %s", id, node, name)
		}
		if node.SchemaVersion != intelligence.SchemaVersion() {
			t.Errorf("test node %s schema version = %v, want %v", id, node.SchemaVersion, intelligence.SchemaVersion())
		}
		if node.SourceSpan.File != "app/internal_test.go" || node.SourceSpan.StartLine == 0 {
			t.Errorf("test node %s span = %+v, want app/internal_test.go with a line", id, node.SourceSpan)
		}
		if err := node.SourceSpan.Validate(); err != nil {
			t.Errorf("test node %s span invalid: %v", id, err)
		}
		declares, found := findEdge(result.Graph, appPkgID, intelligence.EdgeDeclares, id)
		if !found {
			t.Errorf("missing declares edge %s -> %s", appPkgID, id)
		} else {
			if declares.Confidence != intelligence.VerifiedStatic {
				t.Errorf("declares edge %s confidence = %v, want verified static", id, declares.Confidence)
			}
			if !strings.HasPrefix(declares.Evidence, "app/internal_test.go:") || !strings.Contains(declares.Evidence, "declares test "+name) {
				t.Errorf("declares edge %s evidence = %q", id, declares.Evidence)
			}
		}
		for _, importPath := range []string{"testing", "example.com/fixture/lib"} {
			ref, found := findEdge(result.Graph, id, intelligence.EdgeReferences, "package:"+importPath)
			if !found {
				t.Errorf("missing references edge %s -> package:%s", id, importPath)
				continue
			}
			if ref.Confidence != intelligence.VerifiedStatic {
				t.Errorf("references edge %s -> %s confidence = %v, want verified static", id, importPath, ref.Confidence)
			}
			if !strings.HasPrefix(ref.Evidence, "app/internal_test.go:") ||
				!strings.Contains(ref.Evidence, "imports "+`"`+importPath+`"`) {
				t.Errorf("references edge %s -> %s evidence = %q", id, importPath, ref.Evidence)
			}
		}
	}

	if _, found := findNode(result.Graph, "test:example.com/fixture/app.TestMain"); found {
		t.Error("TestMain must not be emitted as a test node")
	}
	for _, id := range []string{
		"symbol:example.com/fixture/app.helper",
		"symbol:example.com/fixture/app.helperType",
		"type:example.com/fixture/app.helperType",
		"symbol:example.com/fixture/app.TestInternal",
	} {
		if _, found := findNode(result.Graph, id); found {
			t.Errorf("test file symbol leaked into graph: %s", id)
		}
	}
	for _, node := range result.Graph.Nodes {
		if node.Kind != intelligence.NodeSymbol && node.Kind != intelligence.NodeType {
			continue
		}
		if strings.HasSuffix(node.SourceSpan.File, "_test.go") {
			t.Errorf("node %s of kind %s was emitted from test file %s", node.ID, node.Kind, node.SourceSpan.File)
		}
	}
}

func TestAnalyzeTestsExternalPackageAndDeclaringPackage(t *testing.T) {
	t.Parallel()

	dir := writeFiles(t, map[string]string{
		"go.mod":     fixtureGoMod,
		"lib/lib.go": fixtureLib,
		"app/app.go": fixtureApp,
		"app/internal_test.go": `package app

import "testing"

func TestCollision(t *testing.T) {}
`,
		"app/external_test.go": `package app_test

import (
	"testing"

	"example.com/fixture/app"
)

func TestExternal(t *testing.T) { _ = app.Version }

func TestCollision(t *testing.T) {}
`,
	})
	result, err := analyze.Analyze(analyze.Request{Dir: dir, Tests: true})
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
	internalID := "test:example.com/fixture/app.TestCollision"
	externalID := "test:example.com/fixture/app_test.TestExternal"
	externalCollisionID := "test:example.com/fixture/app_test.TestCollision"
	for _, id := range []string{internalID, externalID, externalCollisionID} {
		if _, found := findNode(result.Graph, id); !found {
			t.Errorf("missing test node %s", id)
		}
	}
	external, found := findNode(result.Graph, externalID)
	if !found {
		t.Fatalf("missing external test node %s", externalID)
	}
	if external.Kind != intelligence.NodeTest || external.Name != "TestExternal" {
		t.Errorf("external test = %+v, want test node TestExternal", external)
	}
	if external.SourceSpan.File != "app/external_test.go" || external.SourceSpan.StartLine == 0 {
		t.Errorf("external test span = %+v, want app/external_test.go with a line", external.SourceSpan)
	}
	if spanErr := external.SourceSpan.Validate(); spanErr != nil {
		t.Errorf("external test span invalid: %v", spanErr)
	}

	declares, found := findEdge(result.Graph, appPkgID, intelligence.EdgeDeclares, externalID)
	if !found {
		t.Fatalf("missing external declares edge %s -> %s", appPkgID, externalID)
	}
	if declares.Confidence != intelligence.VerifiedStatic {
		t.Errorf("external declares confidence = %v, want verified static", declares.Confidence)
	}
	if !strings.HasPrefix(declares.Evidence, "app/external_test.go:") ||
		!strings.Contains(declares.Evidence, "declares test TestExternal") {
		t.Errorf("external declares evidence = %q", declares.Evidence)
	}
	internalDeclares, found := findEdge(result.Graph, appPkgID, intelligence.EdgeDeclares, internalID)
	if !found {
		t.Fatalf("missing internal declares edge %s -> %s", appPkgID, internalID)
	}
	if !strings.HasPrefix(internalDeclares.Evidence, "app/internal_test.go:") {
		t.Errorf("internal declares evidence = %q", internalDeclares.Evidence)
	}

	for _, importPath := range []string{"testing", "example.com/fixture/app"} {
		ref, found := findEdge(result.Graph, externalID, intelligence.EdgeReferences, "package:"+importPath)
		if !found {
			t.Errorf("missing external references edge %s -> package:%s", externalID, importPath)
			continue
		}
		if ref.Confidence != intelligence.VerifiedStatic {
			t.Errorf("external references edge %s confidence = %v, want verified static", importPath, ref.Confidence)
		}
		if !strings.HasPrefix(ref.Evidence, "app/external_test.go:") ||
			!strings.Contains(ref.Evidence, "imports "+`"`+importPath+`"`) {
			t.Errorf("external references edge %s evidence = %q", importPath, ref.Evidence)
		}
	}

	if _, found := findNode(result.Graph, "package:example.com/fixture/app_test"); found {
		t.Error("external test package must not be emitted as a package node")
	}
	if _, found := findNode(result.Graph, "package:example.com/fixture/app.test"); found {
		t.Error("generated test main must not be emitted as a package node")
	}
}

func TestAnalyzeTestsHelperFileImportsReferencedAndNotProductionImports(t *testing.T) {
	t.Parallel()

	dir := writeFiles(t, map[string]string{
		"go.mod":         fixtureGoMod,
		"lib/lib.go":     fixtureLib,
		"extra/extra.go": fixtureExtra,
		"app/app.go":     fixtureApp,
		"app/helpers_test.go": `package app

import "example.com/fixture/extra"

func testHelper() { extra.Helper() }
`,
		"app/internal_test.go": `package app

import "testing"

func TestUsesHelper(t *testing.T) { _ = testHelper }
`,
	})
	result, err := analyze.Analyze(analyze.Request{
		Dir:      dir,
		Patterns: []string{"./app"},
		Tests:    true,
	})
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
	testID := "test:example.com/fixture/app.TestUsesHelper"
	if _, found := findNode(result.Graph, testID); !found {
		t.Fatalf("missing test node %s", testID)
	}
	extraID := "package:example.com/fixture/extra"
	extraNode, found := findNode(result.Graph, extraID)
	if !found {
		t.Fatalf("missing referenced package node %s", extraID)
	}
	if extraNode.Name != "extra" {
		t.Errorf("referenced package name = %q, want extra", extraNode.Name)
	}

	helperRef, found := findEdge(result.Graph, testID, intelligence.EdgeReferences, extraID)
	if !found {
		t.Fatalf("missing references edge from test to helper import %s", extraID)
	}
	if helperRef.Confidence != intelligence.VerifiedStatic {
		t.Errorf("helper references confidence = %v, want verified static", helperRef.Confidence)
	}
	if helperRef.Evidence != `app/helpers_test.go:3 imports "example.com/fixture/extra"` {
		t.Errorf("helper references evidence = %q", helperRef.Evidence)
	}
	testingRef, found := findEdge(result.Graph, testID, intelligence.EdgeReferences, "package:testing")
	if !found {
		t.Fatalf("missing references edge from test to package:testing")
	}
	if testingRef.Evidence != `app/internal_test.go:3 imports "testing"` {
		t.Errorf("testing references evidence = %q", testingRef.Evidence)
	}

	if _, found := findEdge(result.Graph, appPkgID, intelligence.EdgeImports, extraID); found {
		t.Error("test-only import was emitted as a production imports edge")
	}
	if _, found := findEdge(result.Graph, appPkgID, intelligence.EdgeImports, "package:example.com/fixture/lib"); !found {
		t.Error("missing production app imports lib edge")
	}
	if _, found := findEdge(result.Graph, testID, intelligence.EdgeImports, extraID); found {
		t.Error("test node must not have imports edges")
	}
	if _, found := findNode(result.Graph, "symbol:example.com/fixture/app.testHelper"); found {
		t.Error("test helper symbol leaked into graph")
	}
}

func TestAnalyzeTestsCombinedFixtureVariantsAndGraphValid(t *testing.T) {
	t.Parallel()

	dir := writeFiles(t, map[string]string{
		"go.mod":         fixtureGoMod,
		"lib/lib.go":     fixtureLib,
		"extra/extra.go": fixtureExtra,
		"app/app.go":     fixtureApp,
		"app/aaa_test.go": `package app

import (
	"testing"

	"example.com/fixture/lib"
)

func TestInternalUsesHelper(t *testing.T) {
	testHelper(t)
	_ = lib.NewRepo()
}
`,
		"app/helpers_test.go": `package app

import (
	"testing"

	"example.com/fixture/extra"
)

func testHelper(t *testing.T) { extra.Helper() }
`,
		"app/external_test.go": `package app_test

import (
	"testing"

	"example.com/fixture/app"
	"example.com/fixture/lib"
)

func TestExternal(t *testing.T) {
	_ = app.NewService(lib.NewRepo())
}
`,
	})
	req := analyze.Request{Dir: dir, Tests: true}
	result, err := analyze.Analyze(req)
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
	appPkg, found := findNode(result.Graph, appPkgID)
	if !found {
		t.Fatalf("missing package node %s", appPkgID)
	}
	if appPkg.SourceSpan.File != "app/app.go" {
		t.Errorf("production package span was overwritten: %+v, want app/app.go", appPkg.SourceSpan)
	}
	if spanErr := appPkg.SourceSpan.Validate(); spanErr != nil {
		t.Errorf("production package span invalid: %v", spanErr)
	}
	for _, id := range []string{
		"symbol:example.com/fixture/app.NewService",
		"symbol:example.com/fixture/app.Version",
		"type:example.com/fixture/app.Service",
	} {
		node, ok := findNode(result.Graph, id)
		if !ok {
			t.Errorf("missing production node %s", id)
			continue
		}
		if node.SourceSpan.File != "app/app.go" {
			t.Errorf("production node %s span = %+v, want app/app.go", id, node.SourceSpan)
		}
	}
	for _, node := range result.Graph.Nodes {
		if node.Kind != intelligence.NodeSymbol && node.Kind != intelligence.NodeType {
			continue
		}
		if strings.HasSuffix(node.SourceSpan.File, "_test.go") {
			t.Errorf("test file leaked symbol/type node %s from %s", node.ID, node.SourceSpan.File)
		}
	}

	internalID := "test:example.com/fixture/app.TestInternalUsesHelper"
	externalID := "test:example.com/fixture/app_test.TestExternal"
	internal, found := findNode(result.Graph, internalID)
	if !found {
		t.Fatalf("missing internal test node %s", internalID)
	}
	if internal.Kind != intelligence.NodeTest || internal.Name != "TestInternalUsesHelper" ||
		internal.SourceSpan.File != "app/aaa_test.go" || internal.SourceSpan.StartLine == 0 {
		t.Errorf("internal test node = %+v", internal)
	}
	if internal.SchemaVersion != intelligence.SchemaVersion() {
		t.Errorf("internal test schema version = %v, want %v", internal.SchemaVersion, intelligence.SchemaVersion())
	}
	if internal.ModuleVersion != appPkg.ModuleVersion {
		t.Errorf("internal test module version = %q, want %q", internal.ModuleVersion, appPkg.ModuleVersion)
	}
	if spanErr := internal.SourceSpan.Validate(); spanErr != nil {
		t.Errorf("internal test span invalid: %v", spanErr)
	}
	external, found := findNode(result.Graph, externalID)
	if !found {
		t.Fatalf("missing external test node %s", externalID)
	}
	if external.Kind != intelligence.NodeTest || external.Name != "TestExternal" ||
		external.SourceSpan.File != "app/external_test.go" || external.SourceSpan.StartLine == 0 {
		t.Errorf("external test node = %+v", external)
	}
	if external.SchemaVersion != intelligence.SchemaVersion() {
		t.Errorf("external test schema version = %v, want %v", external.SchemaVersion, intelligence.SchemaVersion())
	}
	if spanErr := external.SourceSpan.Validate(); spanErr != nil {
		t.Errorf("external test span invalid: %v", spanErr)
	}

	for id, file := range map[string]string{
		internalID: "app/aaa_test.go",
		externalID: "app/external_test.go",
	} {
		declares, found := findEdge(result.Graph, appPkgID, intelligence.EdgeDeclares, id)
		if !found {
			t.Errorf("missing declares edge %s -> %s", appPkgID, id)
			continue
		}
		if declares.Confidence != intelligence.VerifiedStatic {
			t.Errorf("declares edge %s confidence = %v, want verified static", id, declares.Confidence)
		}
		if !strings.HasPrefix(declares.Evidence, file+":") {
			t.Errorf("declares edge %s evidence = %q, want prefix %s:", id, declares.Evidence, file)
		}
	}

	expectedRefs := map[string][]string{
		internalID: {
			"package:testing",
			"package:example.com/fixture/lib",
			"package:example.com/fixture/extra",
		},
		externalID: {
			"package:testing",
			"package:example.com/fixture/app",
			"package:example.com/fixture/lib",
		},
	}
	for id, targets := range expectedRefs {
		for _, target := range targets {
			ref, found := findEdge(result.Graph, id, intelligence.EdgeReferences, target)
			if !found {
				t.Errorf("missing references edge %s -> %s", id, target)
				continue
			}
			if ref.Confidence != intelligence.VerifiedStatic {
				t.Errorf("references edge %s -> %s confidence = %v, want verified static", id, target, ref.Confidence)
			}
			if !strings.HasSuffix(ref.Evidence, ` imports "`+strings.TrimPrefix(target, "package:")+`"`) {
				t.Errorf("references edge %s -> %s evidence = %q", id, target, ref.Evidence)
			}
		}
	}
	if _, found := findEdge(result.Graph, appPkgID, intelligence.EdgeImports, "package:example.com/fixture/extra"); found {
		t.Error("test-only import was emitted as production imports edge")
	}
	if _, found := findEdge(result.Graph, appPkgID, intelligence.EdgeImports, "package:example.com/fixture/lib"); !found {
		t.Error("missing production imports edge app -> lib")
	}
	if _, found := findNode(result.Graph, "package:example.com/fixture/app_test"); found {
		t.Error("external test package must not be emitted as a package node")
	}
	if _, found := findNode(result.Graph, "package:example.com/fixture/app.test"); found {
		t.Error("generated test main must not be emitted as a package node")
	}

	second, err := analyze.Analyze(req)
	if err != nil {
		t.Fatalf("Analyze second: %v", err)
	}
	if !bytes.Equal(mustMarshalGraph(t, result.Graph), mustMarshalGraph(t, second.Graph)) {
		t.Error("analysis with tests is not deterministic")
	}
}
