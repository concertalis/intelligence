package rules_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
	"github.com/concertalis/intelligence/rules"
)

const layeredConfig = `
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
`

func packageNode(path string, analyzed bool) intelligence.Node {
	node := intelligence.Node{
		ID:   "package:" + path,
		Kind: intelligence.NodePackage,
		Name: path,
	}
	if analyzed {
		node.SourceSpan = contracts.SourceSpan{
			File:        "internal/package.go",
			StartLine:   1,
			StartColumn: 1,
			EndLine:     1,
			EndColumn:   1,
		}
	}
	return node
}

func testEdge(from string, kind intelligence.EdgeKind, to, evidence string) intelligence.Edge {
	return intelligence.Edge{
		From:       from,
		Kind:       kind,
		To:         to,
		Confidence: intelligence.Declared,
		Evidence:   evidence,
	}
}

func layerGraph() intelligence.Graph {
	return intelligence.Graph{
		Nodes: []intelligence.Node{
			packageNode("example.com/app/internal/http", true),
			packageNode("example.com/app/internal/app", true),
			packageNode("example.com/app/internal/domain", true),
		},
		Edges: []intelligence.Edge{
			testEdge("package:example.com/app/internal/http", intelligence.EdgeImports, "package:example.com/app/internal/app", "internal/http/handler.go:4 imports \"example.com/app/internal/app\""),
			testEdge("package:example.com/app/internal/app", intelligence.EdgeImports, "package:example.com/app/internal/domain", "internal/app/service.go:6 imports \"example.com/app/internal/domain\""),
			testEdge("package:example.com/app/internal/http", intelligence.EdgeImports, "package:example.com/app/internal/domain", "internal/http/handler.go:7 imports \"example.com/app/internal/domain\""),
		},
	}
}

func cleanLayerGraph() intelligence.Graph {
	return intelligence.Graph{
		Nodes: []intelligence.Node{
			packageNode("example.com/app/internal/http", true),
			packageNode("example.com/app/internal/app", true),
			packageNode("example.com/app/internal/domain", true),
		},
		Edges: []intelligence.Edge{
			testEdge("package:example.com/app/internal/http", intelligence.EdgeImports, "package:example.com/app/internal/app", "internal/http/handler.go:4 imports \"example.com/app/internal/app\""),
			testEdge("package:example.com/app/internal/app", intelligence.EdgeImports, "package:example.com/app/internal/domain", "internal/app/service.go:6 imports \"example.com/app/internal/domain\""),
		},
	}
}

func mustSnapshot(t *testing.T, graph intelligence.Graph) intelligence.Snapshot {
	t.Helper()
	snapshot, err := intelligence.BuildSnapshot(graph, intelligence.SnapshotMetadata{})
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	return snapshot
}

func mustParse(t *testing.T, text string) rules.Config {
	t.Helper()
	config, err := rules.Parse([]byte(text))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return config
}

func mustRule(t *testing.T, report rules.Report, id string) rules.RuleResult {
	t.Helper()
	for _, result := range report.Rules {
		if result.Rule == id {
			return result
		}
	}
	t.Fatalf("report has no rule %q: %+v", id, report.Rules)
	return rules.RuleResult{}
}

func hasRule(report rules.Report, id string) bool {
	for _, result := range report.Rules {
		if result.Rule == id {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if strings.Contains(value, want) {
			return true
		}
	}
	return false
}

func TestParseAcceptsFullArchitectureDocument(t *testing.T) {
	config := mustParse(t, `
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
  exempt:
    - package: "example.com/app/cmd/app"
      reason: "wires the application together"
  rules:
    forbid_circular_dependencies: true
    forbid_global_services: true
    require_constructor_injection: true
    require_handler_for_messages: true
    require_explicit_route_security: true
  suppressions:
    - rule: layer-dependency
      package: "example.com/app/internal/http/legacy"
      reason: "moves to the application layer in the next release"
`)
	_ = config
}

func TestLayerDependencyViolationReportsImportEvidence(t *testing.T) {
	config := mustParse(t, layeredConfig)
	report, err := rules.Check(mustSnapshot(t, layerGraph()), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(report.Rules) != 1 {
		t.Fatalf("rules = %+v, want only layer-dependency", report.Rules)
	}
	result := mustRule(t, report, "layer-dependency")
	if result.Status != rules.StatusViolation {
		t.Fatalf("status = %q, want violation", result.Status)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", result.Findings)
	}
	finding := result.Findings[0]
	if finding.Rule != "layer-dependency" {
		t.Errorf("finding rule = %q", finding.Rule)
	}
	if finding.Severity != rules.SeverityError {
		t.Errorf("severity = %q, want error", finding.Severity)
	}
	if finding.Package != "example.com/app/internal/http" {
		t.Errorf("package = %q, want importing package path", finding.Package)
	}
	if !containsString(finding.Evidence, "internal/http/handler.go:7") {
		t.Errorf("evidence = %v, want file and line", finding.Evidence)
	}
	if finding.Message == "" {
		t.Errorf("message is empty")
	}
	if finding.Suppression != nil {
		t.Errorf("suppression = %+v, want nil", finding.Suppression)
	}
	if !report.ShouldFail() {
		t.Errorf("ShouldFail = false, want true for an unsuppressed violation")
	}
}

func TestSuppressedViolationStaysInReportAndDoesNotFail(t *testing.T) {
	config := mustParse(t, layeredConfig+`
  suppressions:
    - rule: layer-dependency
      package: "example.com/app/internal/http"
      reason: "legacy handler moves next release"
`)
	report, err := rules.Check(mustSnapshot(t, layerGraph()), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "layer-dependency")
	if result.Status != rules.StatusViolation {
		t.Fatalf("status = %q, want violation", result.Status)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", result.Findings)
	}
	finding := result.Findings[0]
	if finding.Suppression == nil {
		t.Fatalf("suppression is nil, want suppressed finding kept in report")
	}
	if finding.Suppression.Rule != "layer-dependency" ||
		finding.Suppression.Package != "example.com/app/internal/http" ||
		finding.Suppression.Reason != "legacy handler moves next release" {
		t.Errorf("suppression = %+v", finding.Suppression)
	}
	if report.ShouldFail() {
		t.Errorf("ShouldFail = true, want false for a suppressed violation")
	}
	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", report.Warnings)
	}
}

func TestUnmatchedSuppressionBecomesWarning(t *testing.T) {
	t.Run("wrong package leaves finding unsuppressed", func(t *testing.T) {
		config := mustParse(t, layeredConfig+`
  suppressions:
    - rule: layer-dependency
      package: "example.com/app/internal/http/legacy"
      reason: "legacy handler moves next release"
`)
		report, err := rules.Check(mustSnapshot(t, layerGraph()), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "layer-dependency")
		if len(result.Findings) != 1 || result.Findings[0].Suppression != nil {
			t.Fatalf("findings = %+v, want one unsuppressed finding", result.Findings)
		}
		if len(report.Warnings) != 1 {
			t.Fatalf("warnings = %+v, want one", report.Warnings)
		}
		warning := report.Warnings[0]
		if warning.Severity != rules.SeverityWarning {
			t.Errorf("warning severity = %q, want warning", warning.Severity)
		}
		if warning.Rule != "layer-dependency" || warning.Package != "example.com/app/internal/http/legacy" {
			t.Errorf("warning = %+v", warning)
		}
		if warning.Message == "" {
			t.Errorf("warning message is empty")
		}
		if !report.ShouldFail() {
			t.Errorf("ShouldFail = false, want true because finding is unsuppressed")
		}
	})

	t.Run("clean report with unmatched suppression does not fail", func(t *testing.T) {
		config := mustParse(t, layeredConfig+`
  suppressions:
    - rule: layer-dependency
      package: "example.com/app/internal/http/legacy"
      reason: "legacy handler moves next release"
`)
		report, err := rules.Check(mustSnapshot(t, cleanLayerGraph()), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "layer-dependency")
		if result.Status != rules.StatusPass {
			t.Fatalf("status = %q, want pass", result.Status)
		}
		if len(report.Warnings) != 1 {
			t.Fatalf("warnings = %+v, want one", report.Warnings)
		}
		if report.ShouldFail() {
			t.Errorf("ShouldFail = true, want false for warnings only")
		}
	})
}

func TestExemptPackageIsIgnoredByLayerChecks(t *testing.T) {
	config := mustParse(t, layeredConfig+`
  exempt:
    - package: "example.com/app/internal/http"
      reason: "wires the application together"
    - package: "example.com/app/cmd/app"
      reason: "entry point"
`)
	graph := layerGraph()
	graph.Nodes = append(graph.Nodes, packageNode("example.com/app/cmd/app", true))
	graph.Edges = append(graph.Edges, testEdge(
		"package:example.com/app/cmd/app",
		intelligence.EdgeImports,
		"package:example.com/app/internal/domain",
		"cmd/app/main.go:5 imports \"example.com/app/internal/domain\"",
	))
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "layer-dependency")
	if result.Status != rules.StatusPass {
		t.Fatalf("status = %q, reason %q, want pass", result.Status, result.Reason)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("findings = %+v, want none", result.Findings)
	}
	if report.ShouldFail() {
		t.Errorf("ShouldFail = true, want false")
	}
}

func TestCircularDependencyBetweenServices(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    app:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    forbid_circular_dependencies: true
`)
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "service:svc.a", Kind: intelligence.NodeService, Name: "A"},
			{ID: "service:svc.b", Kind: intelligence.NodeService, Name: "B"},
		},
		Edges: []intelligence.Edge{
			testEdge("service:svc.a", intelligence.EdgeInjects, "service:svc.b", "internal/app/a.go:10 injects B"),
			testEdge("service:svc.b", intelligence.EdgeInjects, "service:svc.a", "internal/app/b.go:12 injects A"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "circular-dependency")
	if result.Status != rules.StatusViolation {
		t.Fatalf("status = %q, want violation", result.Status)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %+v, want one cycle", result.Findings)
	}
	finding := result.Findings[0]
	if finding.Rule != "circular-dependency" {
		t.Errorf("rule = %q", finding.Rule)
	}
	if finding.Package != "service:svc.a" {
		t.Errorf("package = %q, want lexicographically first cycle node", finding.Package)
	}
	if len(finding.Evidence) != 2 ||
		!containsString(finding.Evidence, "internal/app/a.go:10") ||
		!containsString(finding.Evidence, "internal/app/b.go:12") {
		t.Errorf("evidence = %v, want both cycle edge evidences", finding.Evidence)
	}
	if !report.ShouldFail() {
		t.Errorf("ShouldFail = false, want true")
	}

	t.Run("through binds edges", func(t *testing.T) {
		bindGraph := intelligence.Graph{
			Nodes: []intelligence.Node{
				{ID: "service:svc.a", Kind: intelligence.NodeService, Name: "A"},
				{ID: "service:svc.b", Kind: intelligence.NodeService, Name: "B"},
			},
			Edges: []intelligence.Edge{
				testEdge("service:svc.a", intelligence.EdgeBinds, "service:svc.b", "container/a.go:3 binds B"),
				testEdge("service:svc.b", intelligence.EdgeBinds, "service:svc.a", "container/b.go:4 binds A"),
			},
		}
		bindReport, err := rules.Check(mustSnapshot(t, bindGraph), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		bindResult := mustRule(t, bindReport, "circular-dependency")
		if bindResult.Status != rules.StatusViolation || len(bindResult.Findings) != 1 {
			t.Fatalf("result = %+v, want one violation", bindResult)
		}
	})
}

func TestBundleReferenceCycle(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    bundles:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    forbid_circular_dependencies: true
`)
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "bundle:orders", Kind: intelligence.NodeBundle, Name: "orders"},
			{ID: "bundle:billing", Kind: intelligence.NodeBundle, Name: "billing"},
		},
		Edges: []intelligence.Edge{
			testEdge("bundle:orders", intelligence.EdgeReferences, "bundle:billing", "bundles/orders.yaml:3 requires billing"),
			testEdge("bundle:billing", intelligence.EdgeReferences, "bundle:orders", "bundles/billing.yaml:3 requires orders"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "circular-dependency")
	if result.Status != rules.StatusViolation {
		t.Fatalf("status = %q, want violation", result.Status)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", result.Findings)
	}
	finding := result.Findings[0]
	if finding.Package != "bundle:billing" {
		t.Errorf("package = %q, want lexicographically first bundle node ID", finding.Package)
	}
	if len(finding.Evidence) != 2 ||
		!containsString(finding.Evidence, "bundles/orders.yaml:3") ||
		!containsString(finding.Evidence, "bundles/billing.yaml:3") {
		t.Errorf("evidence = %v, want both cycle edges", finding.Evidence)
	}
}

func TestIncompleteCoverageNeverPasses(t *testing.T) {
	config := mustParse(t, layeredConfig)
	coverage := query.Coverage{
		Complete: false,
		Reasons:  []string{"package example.com/app/internal/http did not load", "build tag linux missing"},
	}

	t.Run("violation still reported", func(t *testing.T) {
		report, err := rules.Check(mustSnapshot(t, layerGraph()), config, coverage)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "layer-dependency")
		if result.Status != rules.StatusViolation {
			t.Fatalf("status = %q, want violation despite incomplete coverage", result.Status)
		}
		if len(result.Findings) != 1 {
			t.Fatalf("findings = %+v, want one", result.Findings)
		}
	})

	t.Run("clean becomes unknown and repeats reasons", func(t *testing.T) {
		report, err := rules.Check(mustSnapshot(t, cleanLayerGraph()), config, coverage)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "layer-dependency")
		if result.Status != rules.StatusUnknown {
			t.Fatalf("status = %q, want unknown with incomplete coverage", result.Status)
		}
		if result.Reason == "" {
			t.Fatalf("reason is empty, want missing coverage explained")
		}
		for _, reason := range coverage.Reasons {
			if !strings.Contains(result.Reason, reason) {
				t.Errorf("reason %q does not repeat coverage reason %q", result.Reason, reason)
			}
		}
		if report.ShouldFail() {
			t.Errorf("ShouldFail = true, want false for unknown")
		}
	})
}

func TestGlobalServiceAlwaysUnknown(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    app:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    forbid_global_services: true
`)
	report, err := rules.Check(mustSnapshot(t, intelligence.Graph{}), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "global-service")
	if result.Status != rules.StatusUnknown {
		t.Fatalf("status = %q, want unknown", result.Status)
	}
	if result.Reason == "" {
		t.Fatalf("reason is empty, want what is missing")
	}
	if len(result.Findings) != 0 {
		t.Errorf("findings = %+v, want none", result.Findings)
	}
	if report.ShouldFail() {
		t.Errorf("ShouldFail = true, want false")
	}
}

func TestConstructorInjectionAlwaysUnknown(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    app:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    require_constructor_injection: true
`)
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "constructor:app.NewUser", Kind: intelligence.NodeConstructor, Name: "NewUser"},
			{ID: "service:app.UserService", Kind: intelligence.NodeService, Name: "UserService"},
		},
		Edges: []intelligence.Edge{
			testEdge("constructor:app.NewUser", intelligence.EdgeReturns, "service:app.UserService", "internal/app/new.go:8 returns UserService"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "constructor-injection")
	if result.Status != rules.StatusUnknown {
		t.Fatalf("status = %q, want unknown", result.Status)
	}
	if result.Reason == "" {
		t.Fatalf("reason is empty, want what is missing")
	}
	if report.ShouldFail() {
		t.Errorf("ShouldFail = true, want false")
	}
}

func TestRouteSecurityUnknownWithAndWithoutRoutes(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    app:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    require_explicit_route_security: true
`)
	t.Run("no routes", func(t *testing.T) {
		report, err := rules.Check(mustSnapshot(t, intelligence.Graph{}), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "route-security")
		if result.Status != rules.StatusUnknown {
			t.Fatalf("status = %q, want unknown", result.Status)
		}
		if result.Reason == "" {
			t.Fatalf("reason is empty, want missing route descriptor explained")
		}
		if report.ShouldFail() {
			t.Errorf("ShouldFail = true, want false")
		}
	})
	t.Run("with route but no security data", func(t *testing.T) {
		graph := intelligence.Graph{
			Nodes: []intelligence.Node{
				{ID: "route:users.list", Kind: intelligence.NodeRoute, Name: "users.list"},
			},
		}
		report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "route-security")
		if result.Status != rules.StatusUnknown {
			t.Fatalf("status = %q, want unknown", result.Status)
		}
		if result.Reason == "" {
			t.Fatalf("reason is empty, want missing security data explained")
		}
		if len(result.Findings) != 0 {
			t.Fatalf("findings = %+v, want none", result.Findings)
		}
	})
}

func routeSecurityConfig(t *testing.T, extra string) rules.Config {
	t.Helper()
	return mustParse(t, `
architecture:
  rules:
    require_explicit_route_security: true
`+extra)
}

func routeNode(id, file string, line uint32) intelligence.Node {
	return intelligence.Node{
		ID:   id,
		Kind: intelligence.NodeRoute,
		Name: strings.TrimPrefix(id, "route:"),
		SourceSpan: contracts.SourceSpan{
			File:        file,
			StartLine:   line,
			StartColumn: 1,
			EndLine:     line,
			EndColumn:   10,
		},
	}
}

func TestRouteSecurityPassesWithAuthorizes(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			routeNode("route:users.get", "internal/http/routes.go", 12),
			{ID: "handler:users.get", Kind: intelligence.NodeHandler, Name: "users.get"},
			{ID: "permission:users.read", Kind: intelligence.NodePermission, Name: "users.read"},
		},
		Edges: []intelligence.Edge{
			testEdge("route:users.get", intelligence.EdgeHandles, "handler:users.get", "internal/http/routes.go:12 registers users.get"),
			testEdge("route:users.get", intelligence.EdgeAuthorizes, "permission:users.read", "internal/http/routes.go:12 registers users.get"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), routeSecurityConfig(t, ""), query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "route-security")
	if result.Status != rules.StatusPass || result.Reason != "" || len(result.Findings) != 0 {
		t.Fatalf("result = %+v, want pass with no reason or findings", result)
	}
	if report.ShouldFail() {
		t.Error("ShouldFail = true for a pass")
	}
}

func TestRouteSecurityDeclaresViolationWithoutPermission(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			routeNode("route:users.list", "internal/http/routes.go", 10),
			{ID: "handler:users.list", Kind: intelligence.NodeHandler, Name: "users.list"},
		},
		Edges: []intelligence.Edge{
			testEdge("route:users.list", intelligence.EdgeHandles, "handler:users.list", "internal/http/routes.go:10 registers users.list"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), routeSecurityConfig(t, ""), query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "route-security")
	if result.Status != rules.StatusViolation {
		t.Fatalf("status = %q, want violation (reason %q)", result.Status, result.Reason)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", result.Findings)
	}
	finding := result.Findings[0]
	if finding.Rule != "route-security" || finding.Severity != rules.SeverityError {
		t.Errorf("finding = %+v", finding)
	}
	if finding.Package != "route:users.list" {
		t.Errorf("finding package = %q, want route:users.list so it can be suppressed", finding.Package)
	}
	if len(finding.Evidence) != 1 || finding.Evidence[0] != "internal/http/routes.go:10" {
		t.Errorf("finding evidence = %v, want internal/http/routes.go:10", finding.Evidence)
	}
	if !strings.Contains(finding.Message, "permission") {
		t.Errorf("finding message = %q, want the missing declared permission explained", finding.Message)
	}
	if !report.ShouldFail() {
		t.Error("ShouldFail = false for an unsuppressed violation")
	}
}

func TestRouteSecurityUnknownWithoutEdgesExplainsHandlerSymbol(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			routeNode("route:users.list", "internal/http/routes.go", 10),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), routeSecurityConfig(t, ""), query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "route-security")
	if result.Status != rules.StatusUnknown {
		t.Fatalf("status = %q, want unknown when neither edge is present", result.Status)
	}
	for _, want := range []string{"route:users.list", "older http export", "anonymous handler", "HandlerSymbol"} {
		if !strings.Contains(result.Reason, want) {
			t.Errorf("reason = %q, want it to mention %q", result.Reason, want)
		}
	}
	if len(result.Findings) != 0 {
		t.Errorf("findings = %+v, want none", result.Findings)
	}
	if report.ShouldFail() {
		t.Error("ShouldFail = true for an unknown route")
	}
}

func TestRouteSecurityExplainsUncheckedRoutesOnce(t *testing.T) {
	graph := intelligence.Graph{Nodes: []intelligence.Node{
		routeNode("route:users.list", "internal/http/routes.go", 10),
		routeNode("route:users.get", "internal/http/routes.go", 11),
		routeNode("route:users.create", "internal/http/routes.go", 12),
	}}
	report, err := rules.Check(mustSnapshot(t, graph), routeSecurityConfig(t, ""), query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	reason := mustRule(t, report, "route-security").Reason
	if want := "route:users.create, route:users.get, route:users.list"; !strings.Contains(reason, want) {
		t.Errorf("reason = %q, want it to list %q", reason, want)
	}
	if got := strings.Count(reason, "HandlerSymbol"); got != 1 {
		t.Errorf("reason explains the cause %d times, want once: %q", got, reason)
	}
}

func TestRouteSecurityViolationAndUnknownTogether(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			routeNode("route:users.list", "internal/http/routes.go", 10),
			routeNode("route:users.legacy", "internal/http/legacy.go", 20),
			{ID: "handler:users.list", Kind: intelligence.NodeHandler, Name: "users.list"},
		},
		Edges: []intelligence.Edge{
			testEdge("route:users.list", intelligence.EdgeHandles, "handler:users.list", "internal/http/routes.go:10 registers users.list"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), routeSecurityConfig(t, ""), query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "route-security")
	if result.Status != rules.StatusViolation {
		t.Fatalf("status = %q, want violation when a violation and an unknown route appear together", result.Status)
	}
	if len(result.Findings) != 1 || result.Findings[0].Package != "route:users.list" {
		t.Fatalf("findings = %+v, want one for route:users.list", result.Findings)
	}
	if !strings.Contains(result.Reason, "route:users.legacy") {
		t.Errorf("reason = %q, want it to name route:users.legacy as unchecked", result.Reason)
	}
	if !strings.Contains(result.Reason, "could not be checked") {
		t.Errorf("reason = %q, want it to say the route could not be checked", result.Reason)
	}
	if !report.ShouldFail() {
		t.Error("ShouldFail = false for the violation")
	}
}

func TestRouteSecurityPassRequiresCompleteCoverage(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			routeNode("route:users.get", "internal/http/routes.go", 12),
			{ID: "permission:users.read", Kind: intelligence.NodePermission, Name: "users.read"},
		},
		Edges: []intelligence.Edge{
			testEdge("route:users.get", intelligence.EdgeAuthorizes, "permission:users.read", "internal/http/routes.go:12 registers users.get"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), routeSecurityConfig(t, ""), query.Coverage{Complete: false, Reasons: []string{"package example.com/app did not load"}})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "route-security")
	if result.Status != rules.StatusUnknown {
		t.Fatalf("status = %q, want unknown with incomplete coverage", result.Status)
	}
	if !strings.Contains(result.Reason, "package example.com/app did not load") {
		t.Errorf("reason = %q, want it to repeat the coverage reason", result.Reason)
	}
	if len(result.Findings) != 0 {
		t.Errorf("findings = %+v, want none", result.Findings)
	}
}

func TestRouteSecurityPublicRouteSuppressionStaysInReport(t *testing.T) {
	config := routeSecurityConfig(t, `
  suppressions:
    - {rule: route-security, package: "route:health.get", reason: "public health check"}
`)
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			routeNode("route:health.get", "internal/http/health.go", 8),
			{ID: "handler:health.get", Kind: intelligence.NodeHandler, Name: "health.get"},
		},
		Edges: []intelligence.Edge{
			testEdge("route:health.get", intelligence.EdgeHandles, "handler:health.get", "internal/http/health.go:8 registers health.get"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "route-security")
	if result.Status != rules.StatusViolation || len(result.Findings) != 1 {
		t.Fatalf("result = %+v, want one suppressed violation kept in the report", result)
	}
	finding := result.Findings[0]
	if finding.Suppression == nil || finding.Suppression.Reason != "public health check" {
		t.Errorf("finding suppression = %+v, want the recorded reason", finding.Suppression)
	}
	if report.ShouldFail() {
		t.Error("ShouldFail = true for a suppressed violation")
	}
	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none for a matched suppression", report.Warnings)
	}
}

func TestMessageHandlerRule(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    app:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    require_handler_for_messages: true
`)
	t.Run("no messages is unknown", func(t *testing.T) {
		report, err := rules.Check(mustSnapshot(t, intelligence.Graph{}), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "message-handler")
		if result.Status != rules.StatusUnknown {
			t.Fatalf("status = %q, want unknown when there are no messages", result.Status)
		}
		if result.Reason == "" {
			t.Fatalf("reason is empty")
		}
	})
	t.Run("message without handler is violation", func(t *testing.T) {
		graph := intelligence.Graph{
			Nodes: []intelligence.Node{
				{ID: "message:order.created", Kind: intelligence.NodeMessage, Name: "order.created"},
				{ID: "handler:orders", Kind: intelligence.NodeHandler, Name: "orders"},
			},
		}
		report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "message-handler")
		if result.Status != rules.StatusViolation {
			t.Fatalf("status = %q, want violation", result.Status)
		}
		if len(result.Findings) != 1 {
			t.Fatalf("findings = %+v, want one", result.Findings)
		}
		finding := result.Findings[0]
		if finding.Rule != "message-handler" || finding.Severity != rules.SeverityError {
			t.Errorf("finding = %+v", finding)
		}
		if !containsString([]string{finding.Message}, "message:order.created") &&
			!containsString(finding.Evidence, "message:order.created") {
			t.Errorf("finding = %+v, want message identified", finding)
		}
		if !report.ShouldFail() {
			t.Errorf("ShouldFail = false, want true")
		}
	})
	t.Run("event without handler is violation", func(t *testing.T) {
		graph := intelligence.Graph{
			Nodes: []intelligence.Node{
				{ID: "event:order.paid", Kind: intelligence.NodeEvent, Name: "order.paid"},
			},
		}
		report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "message-handler")
		if result.Status != rules.StatusViolation || len(result.Findings) != 1 {
			t.Fatalf("result = %+v, want one violation", result)
		}
	})
	t.Run("connected handles edge passes", func(t *testing.T) {
		graph := intelligence.Graph{
			Nodes: []intelligence.Node{
				{ID: "message:order.created", Kind: intelligence.NodeMessage, Name: "order.created"},
				{ID: "handler:orders", Kind: intelligence.NodeHandler, Name: "orders"},
			},
			Edges: []intelligence.Edge{
				testEdge("handler:orders", intelligence.EdgeHandles, "message:order.created", "handlers/order.go:14 handles order.created"),
			},
		}
		report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		result := mustRule(t, report, "message-handler")
		if result.Status != rules.StatusPass {
			t.Fatalf("status = %q, reason %q, want pass", result.Status, result.Reason)
		}
		if len(result.Findings) != 0 {
			t.Fatalf("findings = %+v, want none", result.Findings)
		}
		if report.ShouldFail() {
			t.Errorf("ShouldFail = true, want false")
		}
	})
}

func TestUnassignedAnalyzedPackageUnknownAndImportedOnlyIgnored(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: []
`)
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			packageNode("example.com/app/internal/http", true),
			packageNode("example.com/app/internal/orphan", true),
			packageNode("example.com/app/internal/importedonly", false),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "layer-dependency")
	if result.Status != rules.StatusUnknown {
		t.Fatalf("status = %q, want unknown for analyzed package outside layers", result.Status)
	}
	if result.Reason == "" || !strings.Contains(result.Reason, "example.com/app/internal/orphan") {
		t.Errorf("reason = %q, want unassigned analyzed package named", result.Reason)
	}
	if strings.Contains(result.Reason, "example.com/app/internal/importedonly") {
		t.Errorf("reason = %q, imported-only package must be outside the rules", result.Reason)
	}
	if len(result.Findings) != 0 {
		t.Errorf("findings = %+v, want none", result.Findings)
	}
	if report.ShouldFail() {
		t.Errorf("ShouldFail = true, want false for unknown")
	}
}

func TestLoaderErrors(t *testing.T) {
	t.Run("oversize parse", func(t *testing.T) {
		data := layeredConfig + "\n" + strings.Repeat("#", 1<<20)
		if _, err := rules.Parse([]byte(data)); err == nil {
			t.Fatalf("Parse accepted %d bytes, want over 1 MiB error", len(data))
		}
	})
	t.Run("oversize LoadFile", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "architecture.yaml")
		data := []byte(strings.Repeat(" ", 1<<20+1))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		if _, err := rules.LoadFile(path); err == nil {
			t.Fatalf("LoadFile accepted %d bytes, want over 1 MiB error", len(data))
		}
	})
	t.Run("LoadFile reads a valid file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "architecture.yaml")
		if err := os.WriteFile(path, []byte(layeredConfig), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		config, err := rules.LoadFile(path)
		if err != nil {
			t.Fatalf("LoadFile: %v", err)
		}
		report, err := rules.Check(mustSnapshot(t, cleanLayerGraph()), config, query.Coverage{Complete: true})
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		if mustRule(t, report, "layer-dependency").Status != rules.StatusPass {
			t.Fatalf("report = %+v, want pass", report)
		}
	})
	t.Run("unknown field", func(t *testing.T) {
		_, err := rules.Parse([]byte(`
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: []
  mystery: true
`))
		if err == nil {
			t.Fatalf("Parse accepted unknown architecture field")
		}
	})
	t.Run("unknown top level field", func(t *testing.T) {
		_, err := rules.Parse([]byte(layeredConfig + "extra: true\n"))
		if err == nil {
			t.Fatalf("Parse accepted unknown top-level field")
		}
	})
	t.Run("extra document", func(t *testing.T) {
		_, err := rules.Parse([]byte(layeredConfig + "---\narchitecture:\n  layers: {}\n"))
		if err == nil {
			t.Fatalf("Parse accepted a second YAML document")
		}
	})
	t.Run("unknown may_depend_on layer", func(t *testing.T) {
		_, err := rules.Parse([]byte(`
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: [missing]
`))
		if err == nil {
			t.Fatalf("Parse accepted unknown layer in may_depend_on")
		}
	})
	t.Run("unknown rule toggle", func(t *testing.T) {
		_, err := rules.Parse([]byte(`
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: []
  rules:
    forbid_everything: true
`))
		if err == nil {
			t.Fatalf("Parse accepted unknown rule toggle")
		}
	})
	t.Run("unknown suppression rule", func(t *testing.T) {
		_, err := rules.Parse([]byte(`
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: []
  suppressions:
    - rule: no-such-rule
      package: "example.com/app/internal/http"
      reason: "test"
`))
		if err == nil {
			t.Fatalf("Parse accepted unknown suppression rule")
		}
	})
	overlapCases := map[string]string{
		"same exact pattern": `
architecture:
  layers:
    a:
      packages: ["example.com/app/x"]
      may_depend_on: []
    b:
      packages: ["example.com/app/x"]
      may_depend_on: []
`,
		"nested wildcards": `
architecture:
  layers:
    a:
      packages: ["example.com/app/..."]
      may_depend_on: []
    b:
      packages: ["example.com/app/internal/..."]
      may_depend_on: []
`,
		"exact inside wildcard": `
architecture:
  layers:
    a:
      packages: ["example.com/app/..."]
      may_depend_on: []
    b:
      packages: ["example.com/app/internal/http"]
      may_depend_on: []
`,
	}
	for name, document := range overlapCases {
		t.Run("overlapping layer patterns "+name, func(t *testing.T) {
			if _, err := rules.Parse([]byte(document)); err == nil {
				t.Fatalf("Parse accepted patterns matching two layers")
			}
		})
	}
	reasonCases := map[string]string{
		"exemption empty reason": `
architecture:
  layers:
    a:
      packages: ["example.com/app/..."]
      may_depend_on: []
  exempt:
    - package: "example.com/app/cmd/app"
      reason: ""
`,
		"exemption whitespace reason": `
architecture:
  layers:
    a:
      packages: ["example.com/app/..."]
      may_depend_on: []
  exempt:
    - package: "example.com/app/cmd/app"
      reason: "   "
`,
		"suppression empty reason": `
architecture:
  layers:
    a:
      packages: ["example.com/app/..."]
      may_depend_on: []
  suppressions:
    - rule: layer-dependency
      package: "example.com/app/internal/http"
      reason: ""
`,
		"suppression whitespace reason": `
architecture:
  layers:
    a:
      packages: ["example.com/app/..."]
      may_depend_on: []
  suppressions:
    - rule: layer-dependency
      package: "example.com/app/internal/http"
      reason: "   "
`,
	}
	for name, document := range reasonCases {
		t.Run(name, func(t *testing.T) {
			if _, err := rules.Parse([]byte(document)); err == nil {
				t.Fatalf("Parse accepted empty or whitespace reason")
			}
		})
	}
}

func TestDisabledRulesOmittedFromReport(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    app:
      packages: ["example.com/app/..."]
      may_depend_on: []
  rules:
    forbid_circular_dependencies: false
    forbid_global_services: true
    require_constructor_injection: false
    require_handler_for_messages: true
    require_explicit_route_security: false
`)
	report, err := rules.Check(mustSnapshot(t, intelligence.Graph{}), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	for _, omitted := range []string{"circular-dependency", "constructor-injection", "route-security"} {
		if hasRule(report, omitted) {
			t.Errorf("disabled rule %q is present in report", omitted)
		}
	}
	for _, present := range []string{"layer-dependency", "global-service", "message-handler"} {
		if !hasRule(report, present) {
			t.Errorf("enabled rule %q is missing from report", present)
		}
	}
}

func TestSelfDependencyAllowed(t *testing.T) {
	config := mustParse(t, `
architecture:
  layers:
    controller:
      packages: ["example.com/app/internal/http/..."]
      may_depend_on: []
`)
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			packageNode("example.com/app/internal/http", true),
			packageNode("example.com/app/internal/http/sub", true),
		},
		Edges: []intelligence.Edge{
			testEdge("package:example.com/app/internal/http", intelligence.EdgeImports, "package:example.com/app/internal/http/sub", "internal/http/handler.go:3 imports \"example.com/app/internal/http/sub\""),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "layer-dependency")
	if result.Status != rules.StatusPass {
		t.Fatalf("status = %q, reason %q, want pass for same-layer dependency", result.Status, result.Reason)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("findings = %+v, want none", result.Findings)
	}
}

func TestPassWhenCompleteAndClean(t *testing.T) {
	config := mustParse(t, layeredConfig+`
  rules:
    forbid_circular_dependencies: true
`)
	graph := cleanLayerGraph()
	graph.Nodes = append(graph.Nodes, intelligence.Node{ID: "bundle:orders", Kind: intelligence.NodeBundle, Name: "orders"})
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	for _, id := range []string{"layer-dependency", "circular-dependency"} {
		result := mustRule(t, report, id)
		if result.Status != rules.StatusPass {
			t.Errorf("%s status = %q, reason %q, want pass", id, result.Status, result.Reason)
		}
		if len(result.Findings) != 0 {
			t.Errorf("%s findings = %+v, want none", id, result.Findings)
		}
	}
	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", report.Warnings)
	}
	if report.ShouldFail() {
		t.Errorf("ShouldFail = true, want false")
	}
}

func TestShouldFailBehavior(t *testing.T) {
	suppression := &rules.Suppression{Rule: "layer-dependency", Package: "pkg", Reason: "accepted"}
	cases := []struct {
		name   string
		report rules.Report
		want   bool
	}{
		{name: "empty report", report: rules.Report{}, want: false},
		{name: "pass", report: rules.Report{Rules: []rules.RuleResult{{Rule: "r", Status: rules.StatusPass}}}, want: false},
		{name: "unknown", report: rules.Report{Rules: []rules.RuleResult{{Rule: "r", Status: rules.StatusUnknown, Reason: "missing"}}}, want: false},
		{
			name: "unknown with finding",
			report: rules.Report{Rules: []rules.RuleResult{{
				Rule: "r", Status: rules.StatusUnknown,
				Findings: []rules.Finding{{Rule: "r", Severity: rules.SeverityError}},
			}}},
			want: false,
		},
		{
			name: "violation with unsuppressed finding",
			report: rules.Report{Rules: []rules.RuleResult{{
				Rule: "r", Status: rules.StatusViolation,
				Findings: []rules.Finding{{Rule: "r", Severity: rules.SeverityError}},
			}}},
			want: true,
		},
		{
			name: "violation with suppressed finding",
			report: rules.Report{Rules: []rules.RuleResult{{
				Rule: "r", Status: rules.StatusViolation,
				Findings: []rules.Finding{{Rule: "r", Severity: rules.SeverityError, Suppression: suppression}},
			}}},
			want: false,
		},
		{
			name:   "warning",
			report: rules.Report{Warnings: []rules.Finding{{Rule: "r", Severity: rules.SeverityWarning}}},
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.report.ShouldFail(); got != tc.want {
				t.Fatalf("ShouldFail() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCheckValidatesSnapshotGraph(t *testing.T) {
	snapshot := intelligence.Snapshot{
		Graph: intelligence.Graph{
			Nodes: []intelligence.Node{
				{ID: "package:example.com/app", Kind: intelligence.NodePackage, Name: "app"},
			},
			Edges: []intelligence.Edge{
				testEdge("package:example.com/app", intelligence.EdgeImports, "package:example.com/missing", "app.go:1 imports missing"),
			},
		},
	}
	config := mustParse(t, layeredConfig)
	if _, err := rules.Check(snapshot, config, query.Coverage{Complete: true}); err == nil {
		t.Fatalf("Check accepted an invalid snapshot graph")
	}
}

func TestLayerDependencyFindsImportedOnlyTarget(t *testing.T) {
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			packageNode("example.com/app/internal/http", true),
			packageNode("example.com/app/internal/domain", false),
		},
		Edges: []intelligence.Edge{
			testEdge("package:example.com/app/internal/http", intelligence.EdgeImports, "package:example.com/app/internal/domain", "internal/http/handler.go:7 imports domain"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), mustParse(t, layeredConfig), query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result := mustRule(t, report, "layer-dependency"); result.Status != rules.StatusViolation || len(result.Findings) != 1 {
		t.Errorf("result = %+v, want one violation although domain was only imported", result)
	}
}

func TestNothingToCheckIsUnknown(t *testing.T) {
	config := mustParse(t, layeredConfig+"  rules: {forbid_circular_dependencies: true}\n")
	report, err := rules.Check(mustSnapshot(t, intelligence.Graph{}), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	for _, id := range []string{"layer-dependency", "circular-dependency"} {
		if result := mustRule(t, report, id); result.Status != rules.StatusUnknown || result.Reason == "" {
			t.Errorf("%s = %+v, want unknown with a reason", id, result)
		}
	}
}

func TestSuppressedViolationKeepsCoverageGap(t *testing.T) {
	config := mustParse(t, layeredConfig+`
  suppressions:
    - {rule: layer-dependency, package: example.com/app/internal/http, reason: "moves next release"}
`)
	report, err := rules.Check(mustSnapshot(t, layerGraph()), config, query.Coverage{Reasons: []string{"package x did not load"}})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "layer-dependency")
	if result.Status != rules.StatusViolation || !strings.Contains(result.Reason, "package x did not load") {
		t.Errorf("result = %+v, want a violation that still names the coverage gap", result)
	}
	if report.ShouldFail() {
		t.Error("ShouldFail = true, want false for a suppressed violation")
	}
}

func TestMessageHandlerFindingCanBeSuppressed(t *testing.T) {
	config := mustParse(t, `
architecture:
  rules: {require_handler_for_messages: true}
  suppressions:
    - {rule: message-handler, package: "message:order.created", reason: "handled by another service"}
`)
	graph := intelligence.Graph{Nodes: []intelligence.Node{{ID: "message:order.created", Kind: intelligence.NodeMessage, Name: "order.created"}}}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if report.ShouldFail() || len(report.Warnings) != 0 {
		t.Errorf("report = %+v, want the finding suppressed", report)
	}
}

// The container descriptor points binds and injects edges from a binding to a
// service, so a cycle is only visible when binds is followed backwards.
func TestCircularDependencyInContainerDescriptorShape(t *testing.T) {
	config := mustParse(t, "architecture:\n  rules: {forbid_circular_dependencies: true}\n")
	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "binding:a", Kind: intelligence.NodeBinding, Name: "a"},
			{ID: "binding:b", Kind: intelligence.NodeBinding, Name: "b"},
			{ID: "service:a", Kind: intelligence.NodeService, Name: "a"},
			{ID: "service:b", Kind: intelligence.NodeService, Name: "b"},
		},
		Edges: []intelligence.Edge{
			testEdge("binding:a", intelligence.EdgeBinds, "service:a", "c.go:1 declares NewA"),
			testEdge("binding:a", intelligence.EdgeInjects, "service:b", "c.go:1 NewA requires b"),
			testEdge("binding:b", intelligence.EdgeBinds, "service:b", "c.go:2 declares NewB"),
		},
	}
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result := mustRule(t, report, "circular-dependency"); result.Status != rules.StatusPass {
		t.Errorf("acyclic container = %+v, want pass", result)
	}

	graph.Edges = append(graph.Edges, testEdge("binding:b", intelligence.EdgeInjects, "service:a", "c.go:2 NewB requires a"))
	report, err = rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	result := mustRule(t, report, "circular-dependency")
	if result.Status != rules.StatusViolation || len(result.Findings) != 1 {
		t.Fatalf("result = %+v, want one violation", result)
	}
	if want := "binding:a -> service:b -> binding:b -> service:a -> binding:a"; !strings.HasSuffix(result.Findings[0].Message, want) {
		t.Errorf("message = %q, want path %q", result.Findings[0].Message, want)
	}
}

func TestCircularDependencyReportsEveryCyclicEdgeOnDenseGraph(t *testing.T) {
	config := mustParse(t, "architecture:\n  rules: {forbid_circular_dependencies: true}\n")
	const count = 60
	name := func(i int) string { return fmt.Sprintf("bundle:b%02d", i) }
	graph := intelligence.Graph{}
	for i := range count {
		graph.Nodes = append(graph.Nodes, intelligence.Node{ID: name(i), Kind: intelligence.NodeBundle, Name: name(i)})
		for j := range i {
			graph.Edges = append(graph.Edges, testEdge(name(j), intelligence.EdgeReferences, name(i), name(j)+" requires "+name(i)))
		}
	}
	// Without a cycle this graph has 2^58 paths from the first bundle to the last.
	report, err := rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if result := mustRule(t, report, "circular-dependency"); result.Status != rules.StatusPass {
		t.Fatalf("acyclic graph = %+v, want pass", result)
	}

	graph.Edges = append(graph.Edges, testEdge(name(count-1), intelligence.EdgeReferences, name(0), "last requires first"))
	report, err = rules.Check(mustSnapshot(t, graph), config, query.Coverage{Complete: true})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	evidence := make(map[string]struct{})
	for _, finding := range mustRule(t, report, "circular-dependency").Findings {
		for _, line := range finding.Evidence {
			evidence[line] = struct{}{}
		}
	}
	if len(evidence) != len(graph.Edges) {
		t.Errorf("findings cite %d edges, want all %d because each lies on a cycle", len(evidence), len(graph.Edges))
	}
}
