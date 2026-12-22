package rules

import (
	"fmt"
	"slices"
	"strings"

	"github.com/concertalis/intelligence"
	"github.com/concertalis/intelligence/query"
)

// Check validates snapshot's graph and config and checks the enabled rules.
// Every enabled rule reports pass, violation or unknown; incomplete coverage
// never yields a pass.
func Check(snapshot intelligence.Snapshot, config Config, coverage query.Coverage) (Report, error) {
	if problems := snapshot.Graph.Validate(); problems != nil {
		return Report{}, fmt.Errorf("rules: snapshot graph is invalid: %w", problems)
	}
	if err := validateConfig(config); err != nil {
		return Report{}, err
	}
	ctx := newCheckContext(snapshot.Graph, config, coverage)
	report := Report{}
	report.Rules = append(report.Rules, checkLayerDependency(ctx))
	if config.Rules.ForbidCircularDependencies {
		report.Rules = append(report.Rules, checkCircularDependency(ctx))
	}
	if config.Rules.ForbidGlobalServices {
		report.Rules = append(report.Rules, checkGlobalService(ctx))
	}
	if config.Rules.RequireConstructorInjection {
		report.Rules = append(report.Rules, checkConstructorInjection(ctx))
	}
	if config.Rules.RequireHandlerForMessages {
		report.Rules = append(report.Rules, checkMessageHandler(ctx))
	}
	if config.Rules.RequireExplicitRouteSecurity {
		report.Rules = append(report.Rules, checkRouteSecurity(ctx))
	}
	applySuppressions(&report, config)
	return report, nil
}

//nolint:govet // fieldalignment: maps and slices are read-only during a check
type checkContext struct {
	graph        intelligence.Graph
	config       Config
	coverage     query.Coverage
	nodes        map[string]intelligence.Node
	packagePaths map[string]string
	layerOf      map[string]string
	exempt       map[string]struct{}
}

func newCheckContext(graph intelligence.Graph, config Config, coverage query.Coverage) *checkContext {
	ctx := &checkContext{
		graph:        graph,
		config:       config,
		coverage:     coverage,
		nodes:        make(map[string]intelligence.Node, len(graph.Nodes)),
		packagePaths: make(map[string]string),
		layerOf:      make(map[string]string),
		exempt:       make(map[string]struct{}, len(config.Exempt)),
	}
	for _, node := range graph.Nodes {
		ctx.nodes[node.ID] = node
		if node.Kind == intelligence.NodePackage {
			ctx.packagePaths[node.ID] = packagePath(node.ID)
		}
	}
	for _, exemption := range config.Exempt {
		ctx.exempt[exemption.Package] = struct{}{}
	}
	layerNames := make([]string, 0, len(config.Layers))
	for name := range config.Layers {
		layerNames = append(layerNames, name)
	}
	slices.Sort(layerNames)
	for _, node := range graph.Nodes {
		if node.Kind != intelligence.NodePackage {
			continue
		}
		path := packagePath(node.ID)
		if _, assigned := ctx.layerOf[path]; assigned {
			continue
		}
		for _, name := range layerNames {
			if layerMatchesPackage(config.Layers[name], path) {
				ctx.layerOf[path] = name
				break
			}
		}
	}
	return ctx
}

func packagePath(nodeID string) string {
	prefix := intelligence.NodePackage.IDPrefix() + ":"
	if path, ok := strings.CutPrefix(nodeID, prefix); ok {
		return path
	}
	return nodeID
}

func layerMatchesPackage(layer Layer, pkg string) bool {
	for _, pattern := range layer.Packages {
		if matchesPattern(pattern, pkg) {
			return true
		}
	}
	return false
}

func coverageIncompleteReason(coverage query.Coverage) string {
	reasons := make([]string, 0, len(coverage.Reasons))
	for _, reason := range coverage.Reasons {
		if strings.TrimSpace(reason) != "" {
			reasons = append(reasons, reason)
		}
	}
	if len(reasons) == 0 {
		return "analysis coverage is incomplete and reported no reason"
	}
	return "analysis coverage is incomplete: " + strings.Join(reasons, "; ")
}

func makeRuleResult(rule string, findings []Finding, unknownReasons []string, coverage query.Coverage) RuleResult {
	if len(findings) > 0 {
		return RuleResult{Rule: rule, Status: StatusViolation, Findings: findings}
	}
	reasons := make([]string, 0, len(unknownReasons)+1)
	for _, reason := range unknownReasons {
		if strings.TrimSpace(reason) != "" {
			reasons = append(reasons, reason)
		}
	}
	if !coverage.Complete {
		reasons = append(reasons, coverageIncompleteReason(coverage))
	}
	if len(reasons) > 0 {
		return RuleResult{Rule: rule, Status: StatusUnknown, Reason: strings.Join(reasons, "; ")}
	}
	return RuleResult{Rule: rule, Status: StatusPass}
}

func checkLayerDependency(ctx *checkContext) RuleResult {
	analyzed := make(map[string]struct{})
	unassigned := make(map[string]struct{})
	for _, node := range ctx.graph.Nodes {
		if node.Kind != intelligence.NodePackage || node.SourceSpan.IsZero() {
			continue
		}
		path := packagePath(node.ID)
		if _, exempt := ctx.exempt[path]; exempt {
			continue
		}
		analyzed[path] = struct{}{}
		if _, layered := ctx.layerOf[path]; !layered {
			unassigned[path] = struct{}{}
		}
	}

	var findings []Finding
	for _, edge := range ctx.graph.Edges {
		if edge.Kind != intelligence.EdgeImports {
			continue
		}
		fromPath, fromOK := ctx.packagePaths[edge.From]
		toPath, toOK := ctx.packagePaths[edge.To]
		if !fromOK || !toOK {
			continue
		}
		if _, exempt := ctx.exempt[fromPath]; exempt {
			continue
		}
		if _, exempt := ctx.exempt[toPath]; exempt {
			continue
		}
		if _, ok := analyzed[fromPath]; !ok {
			continue
		}
		if _, ok := analyzed[toPath]; !ok {
			continue
		}
		fromLayer, fromLayered := ctx.layerOf[fromPath]
		toLayer, toLayered := ctx.layerOf[toPath]
		if !fromLayered || !toLayered {
			continue
		}
		if fromLayer == toLayer ||
			slices.Contains(ctx.config.Layers[fromLayer].MayDependOn, toLayer) {
			continue
		}
		findings = append(findings, Finding{
			Rule:     ruleLayerDependency,
			Severity: SeverityError,
			Message: fmt.Sprintf(
				"package %s in layer %s imports package %s in layer %s, but layer %s may not depend on %s",
				fromPath, fromLayer, toPath, toLayer, fromLayer, toLayer,
			),
			Evidence: []string{edge.Evidence},
			Package:  fromPath,
		})
	}
	slices.SortFunc(findings, compareFindings)

	unknownReasons := []string{}
	if len(unassigned) > 0 {
		paths := make([]string, 0, len(unassigned))
		for path := range unassigned {
			paths = append(paths, path)
		}
		slices.Sort(paths)
		unknownReasons = append(unknownReasons, "analyzed packages belong to no layer and are not exempt: "+strings.Join(paths, ", "))
	}
	return makeRuleResult(ruleLayerDependency, findings, unknownReasons, ctx.coverage)
}

func checkCircularDependency(ctx *checkContext) RuleResult {
	var injectsAndBinds []intelligence.Edge
	var bundleReferences []intelligence.Edge
	for _, edge := range ctx.graph.Edges {
		switch edge.Kind {
		case intelligence.EdgeInjects, intelligence.EdgeBinds:
			injectsAndBinds = append(injectsAndBinds, edge)
		case intelligence.EdgeReferences:
			fromNode, fromOK := ctx.nodes[edge.From]
			toNode, toOK := ctx.nodes[edge.To]
			if fromOK && toOK && fromNode.Kind == intelligence.NodeBundle && toNode.Kind == intelligence.NodeBundle {
				bundleReferences = append(bundleReferences, edge)
			}
		}
	}
	findings := findCycles(injectsAndBinds, "injects and binds")
	findings = append(findings, findCycles(bundleReferences, "bundle references")...)
	slices.SortFunc(findings, compareFindings)
	return makeRuleResult(ruleCircularDependency, findings, nil, ctx.coverage)
}

func findCycles(edges []intelligence.Edge, label string) []Finding {
	outgoing := make(map[string][]intelligence.Edge)
	for _, edge := range edges {
		outgoing[edge.From] = append(outgoing[edge.From], edge)
	}
	starts := make([]string, 0, len(outgoing))
	for start := range outgoing {
		starts = append(starts, start)
	}
	slices.Sort(starts)
	for _, list := range outgoing {
		slices.SortFunc(list, compareEdges)
	}

	seen := make(map[string]struct{})
	var findings []Finding
	for _, start := range starts {
		pathNodes := []string{start}
		pathEdges := make([]intelligence.Edge, 0)
		onPath := map[string]struct{}{start: {}}
		var walk func(current string)
		walk = func(current string) {
			for _, edge := range outgoing[current] {
				next := edge.To
				if next == start {
					cycleEdges := make([]intelligence.Edge, len(pathEdges)+1)
					copy(cycleEdges, pathEdges)
					cycleEdges[len(pathEdges)] = edge
					cycleNodes := make([]string, len(pathNodes))
					copy(cycleNodes, pathNodes)
					packageID := cycleNodes[0]
					for _, id := range cycleNodes[1:] {
						if id < packageID {
							packageID = id
						}
					}
					evidence := make([]string, len(cycleEdges))
					for i, cycleEdge := range cycleEdges {
						evidence[i] = cycleEdge.Evidence
					}
					message := "circular dependency through " + label + ": " +
						strings.Join(append(cycleNodes, start), " -> ")
					key := packageID + "\x00" + message + "\x00" + strings.Join(evidence, "\x00")
					if _, duplicate := seen[key]; !duplicate {
						seen[key] = struct{}{}
						findings = append(findings, Finding{
							Rule:     ruleCircularDependency,
							Severity: SeverityError,
							Message:  message,
							Evidence: evidence,
							Package:  packageID,
						})
					}
					continue
				}
				if next < start {
					continue
				}
				if _, seenOnPath := onPath[next]; seenOnPath {
					continue
				}
				onPath[next] = struct{}{}
				pathNodes = append(pathNodes, next)
				pathEdges = append(pathEdges, edge)
				walk(next)
				pathEdges = pathEdges[:len(pathEdges)-1]
				pathNodes = pathNodes[:len(pathNodes)-1]
				delete(onPath, next)
			}
		}
		walk(start)
	}
	return findings
}

func compareEdges(left, right intelligence.Edge) int {
	if c := strings.Compare(left.To, right.To); c != 0 {
		return c
	}
	if c := strings.Compare(string(left.Kind), string(right.Kind)); c != 0 {
		return c
	}
	return strings.Compare(left.Evidence, right.Evidence)
}

func compareFindings(left, right Finding) int {
	if c := strings.Compare(left.Package, right.Package); c != 0 {
		return c
	}
	if c := strings.Compare(left.Message, right.Message); c != 0 {
		return c
	}
	return strings.Compare(strings.Join(left.Evidence, "\x00"), strings.Join(right.Evidence, "\x00"))
}

func checkGlobalService(ctx *checkContext) RuleResult {
	return makeRuleResult(
		ruleGlobalService,
		nil,
		[]string{"the graph does not separate package variables from constants, so global services cannot be proven"},
		ctx.coverage,
	)
}

func checkConstructorInjection(ctx *checkContext) RuleResult {
	return makeRuleResult(
		ruleConstructorInjection,
		nil,
		[]string{"the graph does not record how services are constructed, so constructor injection cannot be proven"},
		ctx.coverage,
	)
}

func checkMessageHandler(ctx *checkContext) RuleResult {
	messageNodes := make([]intelligence.Node, 0)
	messageIDs := make(map[string]struct{})
	for _, node := range ctx.graph.Nodes {
		if node.Kind != intelligence.NodeMessage && node.Kind != intelligence.NodeEvent {
			continue
		}
		messageNodes = append(messageNodes, node)
		messageIDs[node.ID] = struct{}{}
	}
	slices.SortFunc(messageNodes, func(left, right intelligence.Node) int {
		return strings.Compare(left.ID, right.ID)
	})
	if len(messageNodes) == 0 {
		return makeRuleResult(
			ruleMessageHandler,
			nil,
			[]string{"no message or event nodes in the graph; no message descriptor is available"},
			ctx.coverage,
		)
	}
	handled := make(map[string]struct{})
	for _, edge := range ctx.graph.Edges {
		if edge.Kind != intelligence.EdgeHandles {
			continue
		}
		if _, ok := messageIDs[edge.From]; ok {
			handled[edge.From] = struct{}{}
		}
		if _, ok := messageIDs[edge.To]; ok {
			handled[edge.To] = struct{}{}
		}
	}
	findings := make([]Finding, 0)
	for _, node := range messageNodes {
		if _, ok := handled[node.ID]; ok {
			continue
		}
		findings = append(findings, Finding{
			Rule:     ruleMessageHandler,
			Severity: SeverityError,
			Message:  fmt.Sprintf("%s %s has no connected handles edge", node.Kind, node.ID),
			Evidence: []string{nodeEvidence(node)},
		})
	}
	return makeRuleResult(ruleMessageHandler, findings, nil, ctx.coverage)
}

func checkRouteSecurity(ctx *checkContext) RuleResult {
	routeCount := 0
	for _, node := range ctx.graph.Nodes {
		if node.Kind == intelligence.NodeRoute {
			routeCount++
		}
	}
	reason := "no route nodes in the graph; no route descriptor is available"
	if routeCount > 0 {
		reason = "routes are present, but http descriptors do not export authorizes edges, so explicit route security cannot be proven"
	}
	return makeRuleResult(ruleRouteSecurity, nil, []string{reason}, ctx.coverage)
}

func applySuppressions(report *Report, config Config) {
	matched := make([]bool, len(config.Suppressions))
	for ruleIndex := range report.Rules {
		for findingIndex := range report.Rules[ruleIndex].Findings {
			finding := &report.Rules[ruleIndex].Findings[findingIndex]
			for suppressionIndex, suppression := range config.Suppressions {
				if suppression.Rule != finding.Rule || suppression.Package != finding.Package {
					continue
				}
				matched[suppressionIndex] = true
				if finding.Suppression == nil {
					applied := suppression
					finding.Suppression = &applied
				}
			}
		}
	}
	for suppressionIndex, suppression := range config.Suppressions {
		if matched[suppressionIndex] {
			continue
		}
		applied := suppression
		report.Warnings = append(report.Warnings, Finding{
			Rule:        suppression.Rule,
			Severity:    SeverityWarning,
			Message:     fmt.Sprintf("suppression for rule %q on package %q matches no finding", suppression.Rule, suppression.Package),
			Evidence:    []string{suppression.Reason},
			Package:     suppression.Package,
			Suppression: &applied,
		})
	}
}
