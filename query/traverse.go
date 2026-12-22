package query

import (
	"fmt"
	"slices"
	"sort"

	"github.com/concertalis/intelligence"
)

type edgeStep struct {
	edge intelligence.Edge
	next string
}

type reachedNode struct {
	edge     *intelligence.Edge
	distance int
}

func edgeKeyLess(a, b intelligence.Edge) bool {
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	if a.From != b.From {
		return a.From < b.From
	}
	if a.To != b.To {
		return a.To < b.To
	}
	if a.Evidence != b.Evidence {
		return a.Evidence < b.Evidence
	}
	return false
}

func sortSteps(steps []edgeStep) {
	sort.Slice(steps, func(i, j int) bool {
		if edgeKeyLess(steps[i].edge, steps[j].edge) {
			return true
		}
		if edgeKeyLess(steps[j].edge, steps[i].edge) {
			return false
		}
		return steps[i].next < steps[j].next
	})
}

// bfs explores nodes at most depth edges from startID, visiting each node once
// up to MaxVisited including startID. Steps are processed in edge-key order so
// both the edge chosen on a tie and the cut-off at MaxVisited are deterministic.
func (index *Index) bfs(startID string, depth int, includeRoot bool, transitions func(current string, kind intelligence.NodeKind) []edgeStep) ([]Item, bool, bool) {
	reached := map[string]reachedNode{
		startID: {distance: 0},
	}
	queue := []string{startID}
	truncatedByDepth := false
	visitCapHit := false

	for head := 0; head < len(queue); head++ {
		current := queue[head]
		currentReached := reached[current]
		steps := transitions(current, index.nodes[current].Kind)
		if len(steps) == 0 {
			continue
		}
		sortSteps(steps)
		if currentReached.distance >= depth {
			for i, step := range steps {
				if i > 0 && step == steps[i-1] {
					continue
				}
				if _, ok := reached[step.next]; !ok {
					truncatedByDepth = true
					break
				}
			}
			continue
		}
		nextDistance := currentReached.distance + 1
		for i, step := range steps {
			if i > 0 && step == steps[i-1] {
				continue
			}
			next := step.next
			if existing, ok := reached[next]; ok {
				if existing.distance == nextDistance && existing.edge != nil && edgeKeyLess(step.edge, *existing.edge) {
					edgeCopy := step.edge
					existing.edge = &edgeCopy
					reached[next] = existing
				}
				continue
			}
			if len(reached) >= MaxVisited {
				visitCapHit = true
				break
			}
			edgeCopy := step.edge
			reached[next] = reachedNode{distance: nextDistance, edge: &edgeCopy}
			queue = append(queue, next)
		}
		if visitCapHit {
			break
		}
	}

	items := make([]Item, 0, len(reached))
	for id, node := range reached {
		if id == startID && !includeRoot {
			continue
		}
		var edge *intelligence.Edge
		if id != startID {
			edge = node.edge
		}
		items = append(items, Item{
			Node:     index.nodes[id],
			Distance: node.distance,
			Edge:     edge,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Distance != items[j].Distance {
			return items[i].Distance < items[j].Distance
		}
		return items[i].Node.ID < items[j].Node.ID
	})
	return items, truncatedByDepth, visitCapHit
}

// Dependencies returns nodes reachable from nodeID along outgoing edges for
// Forward or incoming edges for Reverse, excluding nodeID itself.
func (index *Index) Dependencies(nodeID string, direction Direction, opts Options) (Result, error) {
	depth, pageSize, err := resolveOptions(opts)
	if err != nil {
		return Result{}, err
	}
	if direction != Forward && direction != Reverse {
		return Result{}, fmt.Errorf("query: unknown direction %q", direction)
	}
	if _, ok := index.nodes[nodeID]; !ok {
		return Result{}, unknownNodeError(nodeID)
	}
	args := []string{nodeID, string(direction)}
	offset, err := index.resolveCursor(opts.Cursor, queryDependencies, args, depth, pageSize)
	if err != nil {
		return Result{}, err
	}
	transitions := func(current string, _ intelligence.NodeKind) []edgeStep {
		var edgeIndices []int
		if direction == Forward {
			edgeIndices = index.outgoing[current]
		} else {
			edgeIndices = index.incoming[current]
		}
		steps := make([]edgeStep, 0, len(edgeIndices))
		for _, edgeIndex := range edgeIndices {
			edge := index.edges[edgeIndex]
			next := edge.To
			if direction == Reverse {
				next = edge.From
			}
			steps = append(steps, edgeStep{edge: edge, next: next})
		}
		return steps
	}
	items, truncatedByDepth, visitCapHit := index.bfs(nodeID, depth, false, transitions)
	page, start, end, err := index.paginate(queryDependencies, args, depth, pageSize, offset, len(items), truncatedByDepth, visitCapHit)
	if err != nil {
		return Result{}, err
	}
	return Result{Page: page, Items: cloneItems(items, start, end)}, nil
}

// RouteTrace returns the route at distance 0 with a nil edge and everything
// reachable from it along outgoing edges and incoming declares edges. Incoming
// handles and authorizes edges of the route itself also count. The trace stops
// at a package, so it never enters other routes declared beside this one.
// Coverage names a missing handler edge, and names missing security data only
// when neither a handles nor an authorizes edge is present: a route with a
// handles edge and no authorizes edge declares no permission, which is known.
// routeID must name a route node.
func (index *Index) RouteTrace(routeID string, opts Options) (Result, error) {
	depth, pageSize, err := resolveOptions(opts)
	if err != nil {
		return Result{}, err
	}
	node, ok := index.nodes[routeID]
	if !ok {
		return Result{}, unknownNodeError(routeID)
	}
	if node.Kind != intelligence.NodeRoute {
		return Result{}, fmt.Errorf("query: node %q is not a route", routeID)
	}
	args := []string{routeID}
	offset, err := index.resolveCursor(opts.Cursor, queryRouteTrace, args, depth, pageSize)
	if err != nil {
		return Result{}, err
	}
	transitions := func(current string, kind intelligence.NodeKind) []edgeStep {
		if kind == intelligence.NodePackage {
			return nil
		}
		steps := make([]edgeStep, 0, len(index.outgoing[current])+len(index.incoming[current]))
		for _, edgeIndex := range index.outgoing[current] {
			edge := index.edges[edgeIndex]
			steps = append(steps, edgeStep{edge: edge, next: edge.To})
		}
		for _, edgeIndex := range index.incoming[current] {
			edge := index.edges[edgeIndex]
			if edge.Kind == intelligence.EdgeDeclares || current == routeID &&
				(edge.Kind == intelligence.EdgeHandles || edge.Kind == intelligence.EdgeAuthorizes) {
				steps = append(steps, edgeStep{edge: edge, next: edge.From})
			}
		}
		return steps
	}
	items, truncatedByDepth, visitCapHit := index.bfs(routeID, depth, true, transitions)
	page, start, end, err := index.paginate(queryRouteTrace, args, depth, pageSize, offset, len(items), truncatedByDepth, visitCapHit)
	if err != nil {
		return Result{}, err
	}
	page.Coverage = withGaps(page.Coverage, index.routeGaps(routeID)...)
	return Result{Page: page, Items: cloneItems(items, start, end)}, nil
}

func (index *Index) routeGaps(routeID string) []string {
	var gaps []string
	hasHandles := index.connected(routeID, intelligence.EdgeHandles)
	if !hasHandles {
		gaps = append(gaps, routeID+" has no handles edge, so its handler is unknown")
	}
	if !hasHandles && !index.connected(routeID, intelligence.EdgeAuthorizes) {
		gaps = append(gaps, routeID+" has no authorizes edge, so its security is unknown")
	}
	return gaps
}

func (index *Index) connected(nodeID string, kind intelligence.EdgeKind) bool {
	hasKind := func(edgeIndex int) bool { return index.edges[edgeIndex].Kind == kind }
	return slices.ContainsFunc(index.outgoing[nodeID], hasKind) ||
		slices.ContainsFunc(index.incoming[nodeID], hasKind)
}

func (index *Index) appendOutgoingKind(steps *[]edgeStep, from string, kind intelligence.EdgeKind) {
	for _, edgeIndex := range index.outgoing[from] {
		edge := index.edges[edgeIndex]
		if edge.Kind == kind {
			*steps = append(*steps, edgeStep{edge: edge, next: edge.To})
		}
	}
}

// impactSteps stops at a test: nothing depends on one, and its declaring package
// is not affected by what the test references.
func (index *Index) impactSteps(startID, current string, kind intelligence.NodeKind) []edgeStep {
	if kind == intelligence.NodeTest {
		return nil
	}
	steps := make([]edgeStep, 0, len(index.incoming[current]))
	for _, edgeIndex := range index.incoming[current] {
		edge := index.edges[edgeIndex]
		steps = append(steps, edgeStep{edge: edge, next: edge.From})
	}
	switch kind {
	case intelligence.NodeBinding:
		index.appendOutgoingKind(&steps, current, intelligence.EdgeBinds)
	case intelligence.NodeConstructor:
		index.appendOutgoingKind(&steps, current, intelligence.EdgeReturns)
	case intelligence.NodePackage:
		if current == startID {
			index.appendOutgoingKind(&steps, current, intelligence.EdgeDeclares)
		}
	}
	return steps
}

// Impact returns what a change to nodeID may affect, excluding nodeID itself.
func (index *Index) Impact(nodeID string, opts Options) (Result, error) {
	depth, pageSize, err := resolveOptions(opts)
	if err != nil {
		return Result{}, err
	}
	if _, ok := index.nodes[nodeID]; !ok {
		return Result{}, unknownNodeError(nodeID)
	}
	args := []string{nodeID}
	offset, err := index.resolveCursor(opts.Cursor, queryImpact, args, depth, pageSize)
	if err != nil {
		return Result{}, err
	}
	transitions := func(current string, kind intelligence.NodeKind) []edgeStep {
		return index.impactSteps(nodeID, current, kind)
	}
	items, truncatedByDepth, visitCapHit := index.bfs(nodeID, depth, false, transitions)
	page, start, end, err := index.paginate(queryImpact, args, depth, pageSize, offset, len(items), truncatedByDepth, visitCapHit)
	if err != nil {
		return Result{}, err
	}
	return Result{Page: page, Items: cloneItems(items, start, end)}, nil
}

func (index *Index) appendTestSelectionEdges(steps *[]edgeStep, pkg string) {
	for _, edgeIndex := range index.outgoing[pkg] {
		edge := index.edges[edgeIndex]
		if edge.Kind != intelligence.EdgeDeclares {
			continue
		}
		if target, ok := index.nodes[edge.To]; ok && target.Kind == intelligence.NodeTest {
			*steps = append(*steps, edgeStep{edge: edge, next: edge.To})
		}
	}
	for _, edgeIndex := range index.incoming[pkg] {
		edge := index.edges[edgeIndex]
		if edge.Kind != intelligence.EdgeReferences {
			continue
		}
		if source, ok := index.nodes[edge.From]; ok && source.Kind == intelligence.NodeTest {
			*steps = append(*steps, edgeStep{edge: edge, next: edge.From})
		}
	}
}

// AffectedTests returns tests after a change to nodeID. A path uses the Impact
// rules to an affected package and then one edge to a test, and stops at the
// test. A changed test selects itself at distance 0 with a nil edge. Selection is
// exhaustive only with complete coverage and when the full selection across all
// pages equals every test node in the graph. A graph with no test nodes is
// reported as a coverage gap.
func (index *Index) AffectedTests(nodeID string, opts Options) (AffectedTestsResult, error) {
	depth, pageSize, err := resolveOptions(opts)
	if err != nil {
		return AffectedTestsResult{}, err
	}
	node, ok := index.nodes[nodeID]
	if !ok {
		return AffectedTestsResult{}, unknownNodeError(nodeID)
	}
	args := []string{nodeID}
	offset, err := index.resolveCursor(opts.Cursor, queryAffectedTests, args, depth, pageSize)
	if err != nil {
		return AffectedTestsResult{}, err
	}
	transitions := func(current string, kind intelligence.NodeKind) []edgeStep {
		steps := index.impactSteps(nodeID, current, kind)
		if kind == intelligence.NodePackage {
			index.appendTestSelectionEdges(&steps, current)
		}
		return steps
	}
	items, truncatedByDepth, visitCapHit := index.bfs(nodeID, depth, node.Kind == intelligence.NodeTest, transitions)
	tests := make([]Item, 0, len(index.testIDs))
	for _, item := range items {
		if item.Node.Kind == intelligence.NodeTest {
			tests = append(tests, item)
		}
	}

	selection := SelectionCandidate
	if index.coverage.Complete && len(index.testIDs) > 0 {
		selected := make([]string, len(tests))
		for i, item := range tests {
			selected[i] = item.Node.ID
		}
		sort.Strings(selected)
		if slices.Equal(selected, index.testIDs) {
			selection = SelectionExhaustive
		}
	}

	page, start, end, err := index.paginate(queryAffectedTests, args, depth, pageSize, offset, len(tests), truncatedByDepth, visitCapHit)
	if err != nil {
		return AffectedTestsResult{}, err
	}
	if len(index.testIDs) == 0 {
		page.Coverage = withGaps(page.Coverage, "the graph has no test nodes, so affected tests are unknown")
	}
	return AffectedTestsResult{Page: page, Selection: selection, Tests: cloneItems(tests, start, end)}, nil
}
