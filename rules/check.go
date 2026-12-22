package rules

import (
	"fmt"
	"slices"
	"strconv"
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
	reasons := make([]string, 0, len(unknownReasons)+1)
	for _, reason := range unknownReasons {
		if strings.TrimSpace(reason) != "" {
			reasons = append(reasons, reason)
		}
	}
	if !coverage.Complete {
		reasons = append(reasons, coverageIncompleteReason(coverage))
	}
	result := RuleResult{Rule: rule, Status: StatusPass, Reason: strings.Join(reasons, "; "), Findings: findings}
	switch {
	case len(findings) > 0:
		result.Status = StatusViolation
	case len(reasons) > 0:
		result.Status = StatusUnknown
	}
	return result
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
	if len(analyzed) == 0 {
		unknownReasons = append(unknownReasons, "the graph has no analyzed package that is not exempt, so no imports were checked")
	}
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

// dependencyArc is one step of a dependency path and the edge that proves it.
type dependencyArc struct {
	from string
	to   string
	edge intelligence.Edge
}

func checkCircularDependency(ctx *checkContext) RuleResult {
	checkable := false
	for _, node := range ctx.graph.Nodes {
		switch node.Kind {
		case intelligence.NodeBinding, intelligence.NodeBundle, intelligence.NodeConstructor, intelligence.NodeService:
			checkable = true
		}
	}

	var services []dependencyArc
	var bundles []dependencyArc
	for _, edge := range ctx.graph.Edges {
		arc := dependencyArc{from: edge.From, to: edge.To, edge: edge}
		switch edge.Kind {
		case intelligence.EdgeInjects:
			services = append(services, arc)
		case intelligence.EdgeBinds:
			// A binding both binds its own service and injects the services it
			// needs. A service therefore depends on its binding, against the
			// direction of the binds edge.
			if ctx.nodes[edge.From].Kind == intelligence.NodeBinding {
				arc.from, arc.to = edge.To, edge.From
			}
			services = append(services, arc)
		case intelligence.EdgeReferences:
			if ctx.nodes[edge.From].Kind == intelligence.NodeBundle && ctx.nodes[edge.To].Kind == intelligence.NodeBundle {
				bundles = append(bundles, arc)
			}
		}
	}
	findings := findCycles(services, "injects and binds")
	findings = append(findings, findCycles(bundles, "bundle references")...)
	slices.SortFunc(findings, compareFindings)

	var unknownReasons []string
	if !checkable {
		unknownReasons = append(unknownReasons, "the graph has no service, binding, constructor or bundle nodes; no container or kernel descriptor is available")
	}
	return makeRuleResult(ruleCircularDependency, findings, unknownReasons, ctx.coverage)
}

// findCycles reports enough cycles to cover every arc that lies on one, each the
// shortest through its first uncovered arc. Listing every distinct cycle would
// take exponential time on a densely linked graph.
func findCycles(arcs []dependencyArc, label string) []Finding {
	arcs = slices.Clone(arcs)
	slices.SortFunc(arcs, compareArcs)
	outgoing := make(map[string][]dependencyArc)
	for _, arc := range arcs {
		outgoing[arc.from] = append(outgoing[arc.from], arc)
	}
	components := cyclicComponents(arcs, outgoing)

	covered := make(map[[2]string]struct{})
	var findings []Finding
	for _, arc := range arcs {
		if components[arc.from] != components[arc.to] {
			continue
		}
		if _, done := covered[[2]string{arc.from, arc.to}]; done {
			continue
		}
		cycle := append([]dependencyArc{arc}, shortestPath(arc.to, arc.from, outgoing, components)...)
		for _, step := range cycle {
			covered[[2]string{step.from, step.to}] = struct{}{}
		}
		findings = append(findings, cycleFinding(cycle, label))
	}
	return findings
}

// cyclicComponents numbers the strongly connected components with Tarjan's
// algorithm. An arc lies on a cycle exactly when both ends share a component.
func cyclicComponents(arcs []dependencyArc, outgoing map[string][]dependencyArc) map[string]int {
	order := make(map[string]int)
	low := make(map[string]int)
	components := make(map[string]int)
	var stack []string
	var visit func(node string)
	visit = func(node string) {
		order[node] = len(order) + 1
		low[node] = order[node]
		stack = append(stack, node)
		for _, arc := range outgoing[node] {
			if _, seen := order[arc.to]; !seen {
				visit(arc.to)
				low[node] = min(low[node], low[arc.to])
			} else if _, closed := components[arc.to]; !closed {
				low[node] = min(low[node], order[arc.to])
			}
		}
		if low[node] != order[node] {
			return
		}
		for {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			components[last] = order[node]
			if last == node {
				return
			}
		}
	}
	for _, arc := range arcs {
		if _, seen := order[arc.from]; !seen {
			visit(arc.from)
		}
	}
	return components
}

// shortestPath returns the arcs from start to goal, which share a component. It
// is empty when they are the same node.
func shortestPath(start, goal string, outgoing map[string][]dependencyArc, components map[string]int) []dependencyArc {
	arrival := map[string]dependencyArc{start: {}}
	queue := []string{start}
	for head := 0; head < len(queue); head++ {
		if _, found := arrival[goal]; found {
			break
		}
		for _, arc := range outgoing[queue[head]] {
			if components[arc.to] != components[goal] {
				continue
			}
			if _, seen := arrival[arc.to]; seen {
				continue
			}
			arrival[arc.to] = arc
			queue = append(queue, arc.to)
		}
	}
	var path []dependencyArc
	for node := goal; node != start; node = arrival[node].from {
		path = append(path, arrival[node])
	}
	slices.Reverse(path)
	return path
}

// cycleFinding describes cycle starting from its lexicographically first node.
func cycleFinding(cycle []dependencyArc, label string) Finding {
	first := 0
	for i, arc := range cycle {
		if arc.from < cycle[first].from {
			first = i
		}
	}
	names := make([]string, 0, len(cycle)+1)
	evidence := make([]string, 0, len(cycle))
	for i := range cycle {
		arc := cycle[(first+i)%len(cycle)]
		names = append(names, arc.from)
		evidence = append(evidence, arc.edge.Evidence)
	}
	names = append(names, names[0])
	return Finding{
		Rule:     ruleCircularDependency,
		Severity: SeverityError,
		Message:  "circular dependency through " + label + ": " + strings.Join(names, " -> "),
		Evidence: evidence,
		Package:  names[0],
	}
}

func compareArcs(left, right dependencyArc) int {
	if c := strings.Compare(left.from, right.from); c != 0 {
		return c
	}
	if c := strings.Compare(left.to, right.to); c != 0 {
		return c
	}
	if c := strings.Compare(string(left.edge.Kind), string(right.edge.Kind)); c != 0 {
		return c
	}
	return strings.Compare(left.edge.Evidence, right.edge.Evidence)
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
			Package:  node.ID,
		})
	}
	return makeRuleResult(ruleMessageHandler, findings, nil, ctx.coverage)
}

// checkRouteSecurity checks that every route declares a permission through an
// authorizes edge. A route with a handles edge and no authorizes edge is a
// violation; a route with neither edge is unknown because the data may be
// missing from an older http export or an anonymous handler. A pass means every
// route declares a permission; it does not prove that anything enforces it.
func checkRouteSecurity(ctx *checkContext) RuleResult {
	routes := make([]intelligence.Node, 0)
	routeIDs := make(map[string]struct{})
	for _, node := range ctx.graph.Nodes {
		if node.Kind != intelligence.NodeRoute {
			continue
		}
		routes = append(routes, node)
		routeIDs[node.ID] = struct{}{}
	}
	slices.SortFunc(routes, func(left, right intelligence.Node) int {
		return strings.Compare(left.ID, right.ID)
	})
	if len(routes) == 0 {
		return makeRuleResult(
			ruleRouteSecurity,
			nil,
			[]string{"no route nodes in the graph; no route descriptor is available"},
			ctx.coverage,
		)
	}

	hasHandles := make(map[string]struct{})
	hasAuthorizes := make(map[string]struct{})
	for _, edge := range ctx.graph.Edges {
		mark := func(id string) {
			if _, ok := routeIDs[id]; !ok {
				return
			}
			switch edge.Kind {
			case intelligence.EdgeHandles:
				hasHandles[id] = struct{}{}
			case intelligence.EdgeAuthorizes:
				hasAuthorizes[id] = struct{}{}
			}
		}
		mark(edge.From)
		mark(edge.To)
	}

	findings := make([]Finding, 0)
	var unchecked []string
	for _, route := range routes {
		if _, ok := hasAuthorizes[route.ID]; ok {
			continue
		}
		if _, ok := hasHandles[route.ID]; ok {
			findings = append(findings, Finding{
				Rule:     ruleRouteSecurity,
				Severity: SeverityError,
				Message:  fmt.Sprintf("route %s has a handles edge but no authorizes edge, so it declares no permission", route.ID),
				Evidence: []string{routeSecurityEvidence(route)},
				Package:  route.ID,
			})
			continue
		}
		unchecked = append(unchecked, route.ID)
	}
	var unknownReasons []string
	if len(unchecked) > 0 {
		unknownReasons = append(unknownReasons,
			"these routes have neither a handles edge nor an authorizes edge, so their security could not be checked: "+
				strings.Join(unchecked, ", ")+
				"; the data may be missing because it comes from an older http export or from an anonymous handler (HandlerSymbol records a resolvable handler)")
	}
	slices.SortFunc(findings, compareFindings)
	return makeRuleResult(ruleRouteSecurity, findings, unknownReasons, ctx.coverage)
}

func routeSecurityEvidence(route intelligence.Node) string {
	span := route.SourceSpan
	if span.File != "" && span.StartLine > 0 {
		return span.File + ":" + strconv.FormatUint(uint64(span.StartLine), 10)
	}
	return route.ID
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
