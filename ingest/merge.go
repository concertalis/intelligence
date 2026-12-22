package ingest

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
)

// Merge validates each input graph and merges the valid ones into one graph.
//
// An invalid graph contributes nothing and appends one error to Result.Errors.
// Nodes with the same ID and kind are combined, with empty fields filled from
// the other node and fixed, order-independent winners for conflicts. Edges with
// the same key keep the strongest confidence and then the lexicographically
// smallest evidence. Merge also adds declared constructor-to-symbol and
// handler-to-symbol references and inferred package declares edges where the
// evidence is unambiguous.
func Merge(graphs ...intelligence.Graph) (Result, error) {
	errs := make([]error, 0)
	valid := make([]intelligence.Graph, 0, len(graphs))
	for _, graph := range graphs {
		if problems := graph.Validate(); problems != nil {
			errs = append(errs, fmt.Errorf("merge: invalid graph: %w", problems))
			continue
		}
		valid = append(valid, graph)
	}

	byID := make(map[string][]intelligence.Node)
	edgeMap := make(map[string]intelligence.Edge)
	for _, graph := range valid {
		for _, node := range graph.Nodes {
			byID[node.ID] = append(byID[node.ID], node)
		}
		for _, edge := range graph.Edges {
			mergeEdge(edgeMap, edge)
		}
	}

	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	nodes := make([]intelligence.Node, 0, len(ids))
	for _, id := range ids {
		merged, nodeErrs := mergeNodeGroup(id, byID[id])
		nodes = append(nodes, merged)
		errs = append(errs, nodeErrs...)
	}
	slices.SortFunc(nodes, func(left, right intelligence.Node) int {
		return strings.Compare(left.ID, right.ID)
	})

	nodesByID := make(map[string]intelligence.Node, len(nodes))
	for _, node := range nodes {
		nodesByID[node.ID] = node
	}
	addLinks(nodes, nodesByID, edgeMap)

	edges := make([]intelligence.Edge, 0, len(edgeMap))
	for _, edge := range edgeMap {
		edges = append(edges, edge)
	}
	slices.SortFunc(edges, func(left, right intelligence.Edge) int {
		if c := strings.Compare(left.From, right.From); c != 0 {
			return c
		}
		if c := strings.Compare(string(left.Kind), string(right.Kind)); c != 0 {
			return c
		}
		if c := strings.Compare(left.To, right.To); c != 0 {
			return c
		}
		if left.Confidence != right.Confidence {
			if left.Confidence < right.Confidence {
				return -1
			}
			return 1
		}
		return strings.Compare(left.Evidence, right.Evidence)
	})

	graph := intelligence.Graph{Nodes: nodes, Edges: edges}
	if problems := graph.Validate(); problems != nil {
		return Result{}, fmt.Errorf("ingest: merge produced invalid graph: %w", problems)
	}
	sortErrors(errs)
	return Result{Graph: graph, Errors: errs}, nil
}

func mergeNodeGroup(id string, group []intelligence.Node) (intelligence.Node, []error) {
	errs := make([]error, 0)
	kindSet := make(map[intelligence.NodeKind]struct{})
	kinds := make([]intelligence.NodeKind, 0)
	for _, node := range group {
		if _, ok := kindSet[node.Kind]; ok {
			continue
		}
		kindSet[node.Kind] = struct{}{}
		kinds = append(kinds, node.Kind)
	}
	slices.SortFunc(kinds, func(left, right intelligence.NodeKind) int {
		return strings.Compare(string(left), string(right))
	})
	if len(kinds) > 1 {
		names := make([]string, 0, len(kinds))
		for _, kind := range kinds {
			names = append(names, string(kind))
		}
		errs = append(errs, fmt.Errorf("merge: node %s: conflicting kinds %s; kept %s", id, strings.Join(names, ", "), kinds[0]))
	}

	winnerKind := kinds[0]
	sameKind := make([]intelligence.Node, 0, len(group))
	for _, node := range group {
		if node.Kind == winnerKind {
			sameKind = append(sameKind, node)
		}
	}
	merged, fieldErrs := mergeNodeFields(id, winnerKind, sameKind)
	errs = append(errs, fieldErrs...)
	return merged, errs
}

func mergeNodeFields(id string, kind intelligence.NodeKind, nodes []intelligence.Node) (intelligence.Node, []error) {
	errs := make([]error, 0)
	merged := intelligence.Node{ID: id, Kind: kind}

	names := make([]string, 0, len(nodes))
	modules := make([]string, 0, len(nodes))
	revisions := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node.Name != "" {
			names = append(names, node.Name)
		}
		if node.ModuleVersion != "" {
			modules = append(modules, node.ModuleVersion)
		}
		if node.Revision != "" {
			revisions = append(revisions, string(node.Revision))
		}
	}

	nameValues := sortedUnique(names)
	if len(nameValues) > 1 && kind == intelligence.NodeSymbol {
		if reduced, ok := mergeSymbolNames(id, nameValues); ok {
			nameValues = reduced
		}
	}
	if len(nameValues) > 0 {
		merged.Name = nameValues[0]
	}
	if len(nameValues) > 1 {
		errs = append(errs, conflictError(id, "name", nameValues))
	}

	moduleValues := sortedUnique(modules)
	if len(moduleValues) > 0 {
		merged.ModuleVersion = moduleValues[0]
	}
	if len(moduleValues) > 1 {
		errs = append(errs, conflictError(id, "module version", moduleValues))
	}

	revisionValues := sortedUnique(revisions)
	if len(revisionValues) > 0 {
		merged.Revision = contracts.Revision(revisionValues[0])
	}
	if len(revisionValues) > 1 {
		errs = append(errs, conflictError(id, "revision", revisionValues))
	}

	spans := make(map[string]contracts.SourceSpan, len(nodes))
	for _, node := range nodes {
		if node.SourceSpan.IsZero() {
			continue
		}
		spans[spanKey(node.SourceSpan)] = node.SourceSpan
	}
	spanKeys := make([]string, 0, len(spans))
	for key := range spans {
		spanKeys = append(spanKeys, key)
	}
	slices.Sort(spanKeys)
	if len(spanKeys) > 0 {
		merged.SourceSpan = spans[spanKeys[0]]
	}
	if len(spanKeys) > 1 {
		errs = append(errs, conflictError(id, "source span", spanKeys))
	}

	versions := make(map[string]contracts.SchemaVersion, len(nodes))
	for _, node := range nodes {
		if node.SchemaVersion.IsZero() {
			continue
		}
		versions[node.SchemaVersion.String()] = node.SchemaVersion
	}
	versionKeys := make([]string, 0, len(versions))
	for key := range versions {
		versionKeys = append(versionKeys, key)
	}
	slices.Sort(versionKeys)
	if len(versionKeys) > 0 {
		merged.SchemaVersion = versions[versionKeys[0]]
	}
	if len(versionKeys) > 1 {
		errs = append(errs, conflictError(id, "schema version", versionKeys))
	}

	return merged, errs
}

// mergeSymbolNames accepts the full import-path spelling and the analyzer's
// shorter Func or Receiver.Method spelling for one symbol node. The shortest
// spelling wins and no conflict is recorded. An unrelated name stays a
// conflict.
func mergeSymbolNames(id string, names []string) ([]string, bool) {
	subject, ok := strings.CutPrefix(id, "symbol:")
	if !ok {
		return names, false
	}
	for _, name := range names {
		if name != subject && !strings.HasSuffix(subject, "."+name) {
			return names, false
		}
	}
	slices.SortFunc(names, func(left, right string) int {
		if len(left) != len(right) {
			return len(left) - len(right)
		}
		return strings.Compare(left, right)
	})
	return names[:1], true
}

func sortedUnique(values []string) []string {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			set[value] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	slices.Sort(out)
	return out
}

func spanKey(span contracts.SourceSpan) string {
	return fmt.Sprintf("%s:%d:%d:%d:%d", span.File, span.StartLine, span.StartColumn, span.EndLine, span.EndColumn)
}

func conflictError(id, field string, values []string) error {
	return fmt.Errorf("merge: node %s: conflicting %s (%s); kept %q", id, field, strings.Join(values, ", "), values[0])
}

func mergeEdge(edges map[string]intelligence.Edge, candidate intelligence.Edge) {
	key := edgeKey(candidate.From, candidate.Kind, candidate.To)
	current, ok := edges[key]
	if !ok || strongerEdge(candidate, current) {
		edges[key] = candidate
	}
}

func edgeKey(from string, kind intelligence.EdgeKind, to string) string {
	return from + "\x00" + string(kind) + "\x00" + to
}

func strongerEdge(candidate, current intelligence.Edge) bool {
	if candidate.Confidence != current.Confidence {
		return candidate.Confidence < current.Confidence
	}
	return candidate.Evidence < current.Evidence
}

func addLinks(nodes []intelligence.Node, nodesByID map[string]intelligence.Node, edges map[string]intelligence.Edge) {
	for _, node := range nodes {
		switch node.Kind {
		case intelligence.NodeConstructor, intelligence.NodeHandler:
		default:
			continue
		}
		_, subject, ok := strings.Cut(node.ID, ":")
		if !ok {
			continue
		}
		symbolID := intelligence.NodeSymbol.IDPrefix() + ":" + subject
		symbol, ok := nodesByID[symbolID]
		if !ok || symbol.Kind != intelligence.NodeSymbol {
			continue
		}
		mergeEdge(edges, intelligence.Edge{
			From:       node.ID,
			Kind:       intelligence.EdgeReferences,
			To:         symbol.ID,
			Confidence: intelligence.Declared,
			Evidence:   fmt.Sprintf("ingest links %s to %s", node.ID, symbol.ID),
		})
	}

	type packageLocation struct {
		id       string
		absolute bool
	}
	packageDirs := make(map[string][]packageLocation)
	for _, node := range nodes {
		if node.Kind != intelligence.NodePackage || node.SourceSpan.IsZero() || node.SourceSpan.File == "" {
			continue
		}
		cleaned := path.Clean(filepath.ToSlash(node.SourceSpan.File))
		dir := path.Dir(cleaned)
		packageDirs[dir] = append(packageDirs[dir], packageLocation{
			id:       node.ID,
			absolute: path.IsAbs(cleaned),
		})
	}
	for _, node := range nodes {
		if node.Kind == intelligence.NodePackage || node.SourceSpan.File == "" || node.SourceSpan.StartLine == 0 {
			continue
		}
		cleaned := path.Clean(filepath.ToSlash(node.SourceSpan.File))
		dir := path.Dir(cleaned)
		locations := packageDirs[dir]
		if len(locations) != 1 {
			continue
		}
		location := locations[0]
		if location.absolute != path.IsAbs(cleaned) {
			continue
		}
		mergeEdge(edges, intelligence.Edge{
			From:       location.id,
			Kind:       intelligence.EdgeDeclares,
			To:         node.ID,
			Confidence: intelligence.Inferred,
			Evidence:   fmt.Sprintf("%s:%d declares %s", node.SourceSpan.File, node.SourceSpan.StartLine, node.ID),
		})
	}
}
