package probe

import (
	"sort"
	"strconv"
	"strings"
)

// --- Node kinds ----------------------------------------------------------

// NodeKind is the kind of a graph node.
type NodeKind string

// The node kinds of specification section 12.1.
const (
	NodePackage          NodeKind = "package"
	NodeSymbol           NodeKind = "symbol"
	NodeType             NodeKind = "type"
	NodeConstructor      NodeKind = "constructor"
	NodeService          NodeKind = "service"
	NodeBinding          NodeKind = "binding"
	NodeBundle           NodeKind = "bundle"
	NodeConfigKey        NodeKind = "config key"
	NodeRoute            NodeKind = "route"
	NodeDTO              NodeKind = "DTO"
	NodeValidator        NodeKind = "validator"
	NodePermission       NodeKind = "permission"
	NodeRepository       NodeKind = "repository"
	NodeMigration        NodeKind = "migration"
	NodeMessage          NodeKind = "message"
	NodeHandler          NodeKind = "handler"
	NodeEvent            NodeKind = "event"
	NodeSchedule         NodeKind = "schedule"
	NodeWorkflow         NodeKind = "workflow"
	NodeTemplate         NodeKind = "template"
	NodeComponent        NodeKind = "component"
	NodeSlot             NodeKind = "slot"
	NodeAsset            NodeKind = "asset"
	NodeTranslationKey   NodeKind = "translation key"
	NodeTest             NodeKind = "test"
	NodeExternalResource NodeKind = "external resource"
)

var nodeKinds = []NodeKind{
	NodePackage, NodeSymbol, NodeType, NodeConstructor, NodeService, NodeBinding,
	NodeBundle, NodeConfigKey, NodeRoute, NodeDTO, NodeValidator, NodePermission,
	NodeRepository, NodeMigration, NodeMessage, NodeHandler, NodeEvent,
	NodeSchedule, NodeWorkflow, NodeTemplate, NodeComponent, NodeSlot, NodeAsset,
	NodeTranslationKey, NodeTest, NodeExternalResource,
}

// ParseNodeKind reads a node kind by name.
func ParseNodeKind(s string) (NodeKind, error) {
	for _, kind := range nodeKinds {
		if string(kind) == s {
			return kind, nil
		}
	}
	return "", &ValidationError{Field: "node.kind", Problem: "unknown node kind " + strconv.Quote(s)}
}

// String renders the kind name.
func (k NodeKind) String() string { return string(k) }

// --- Edge kinds ----------------------------------------------------------

// EdgeKind is the kind of a graph edge.
type EdgeKind string

// The edge kinds of specification section 12.1.
const (
	EdgeDeclares      EdgeKind = "declares"
	EdgeImports       EdgeKind = "imports"
	EdgeImplements    EdgeKind = "implements"
	EdgeBinds         EdgeKind = "binds"
	EdgeInjects       EdgeKind = "injects"
	EdgeDecorates     EdgeKind = "decorates"
	EdgeHandles       EdgeKind = "handles"
	EdgeAccepts       EdgeKind = "accepts"
	EdgeReturns       EdgeKind = "returns"
	EdgeValidates     EdgeKind = "validates"
	EdgeAuthorizes    EdgeKind = "authorizes"
	EdgePublishes     EdgeKind = "publishes"
	EdgeConsumes      EdgeKind = "consumes"
	EdgePersists      EdgeKind = "persists"
	EdgeRenders       EdgeKind = "renders"
	EdgeIncludes      EdgeKind = "includes"
	EdgeReferences    EdgeKind = "references"
	EdgeSchedules     EdgeKind = "schedules"
	EdgeCovers        EdgeKind = "covers"
	EdgeObservedCalls EdgeKind = "observed-calls"
)

var edgeKinds = []EdgeKind{
	EdgeDeclares, EdgeImports, EdgeImplements, EdgeBinds, EdgeInjects,
	EdgeDecorates, EdgeHandles, EdgeAccepts, EdgeReturns, EdgeValidates,
	EdgeAuthorizes, EdgePublishes, EdgeConsumes, EdgePersists, EdgeRenders,
	EdgeIncludes, EdgeReferences, EdgeSchedules, EdgeCovers, EdgeObservedCalls,
}

// ParseEdgeKind reads an edge kind by name.
func ParseEdgeKind(s string) (EdgeKind, error) {
	for _, kind := range edgeKinds {
		if string(kind) == s {
			return kind, nil
		}
	}
	return "", &ValidationError{Field: "edge.kind", Problem: "unknown edge kind " + strconv.Quote(s)}
}

// String renders the kind name.
func (k EdgeKind) String() string { return string(k) }

// --- Confidence ----------------------------------------------------------

// Confidence says how a relationship was established.
type Confidence uint8

// The five confidence categories, in the order section 12.1 lists them. The
// numeric values are for storage and parsing, not for comparison.
const (
	VerifiedStatic Confidence = iota + 1
	Declared
	ObservedRuntime
	Inferred
	Unknown
)

// ParseConfidence reads the lower-case name String renders.
func ParseConfidence(s string) (Confidence, error) {
	switch s {
	case "verified static":
		return VerifiedStatic, nil
	case "declared":
		return Declared, nil
	case "observed runtime":
		return ObservedRuntime, nil
	case "inferred":
		return Inferred, nil
	case "unknown":
		return Unknown, nil
	default:
		return 0, &ValidationError{Field: "edge.confidence", Problem: "unknown confidence " + strconv.Quote(s)}
	}
}

// String renders the lower-case name.
func (c Confidence) String() string {
	switch c {
	case VerifiedStatic:
		return "verified static"
	case Declared:
		return "declared"
	case ObservedRuntime:
		return "observed runtime"
	case Inferred:
		return "inferred"
	case Unknown:
		return "unknown"
	default:
		return "invalid"
	}
}

// --- Graph ---------------------------------------------------------------

// Node is one entity in the graph.
type Node struct {
	ID   string
	Kind NodeKind
	Name string
}

// Edge is one relationship, with the evidence that supports it.
//
// From, kind, to, confidence and evidence read as one sentence; the type is
// small and not hot.
//
//nolint:govet // fieldalignment
type Edge struct {
	From       string
	Kind       EdgeKind
	To         string
	Confidence Confidence
	Evidence   string
}

// Graph is a set of nodes and edges.
type Graph struct {
	Nodes []Node
	Edges []Edge
}

// --- Problems ------------------------------------------------------------

// ProblemKind names a class of graph problem.
type ProblemKind uint8

// The problem kinds.
const (
	InvalidNode ProblemKind = iota + 1
	DuplicateNode
	InvalidEdge
	MissingEndpoint
	MissingEvidence
)

// String renders the human name.
func (k ProblemKind) String() string {
	switch k {
	case InvalidNode:
		return "invalid node"
	case DuplicateNode:
		return "duplicate node"
	case InvalidEdge:
		return "invalid edge"
	case MissingEndpoint:
		return "missing endpoint"
	case MissingEvidence:
		return "missing evidence"
	default:
		return "unknown problem"
	}
}

// Problem is one graph failure.
//
// Kind, subject and detail read as one sentence; the type is small and not hot.
//
//nolint:govet // fieldalignment
type Problem struct {
	Kind    ProblemKind
	Subject string
	Detail  string
}

// Error renders kind, subject and detail.
func (p Problem) Error() string {
	return p.Kind.String() + ": " + p.Subject + ": " + p.Detail
}

// Problems is the full result of a validation pass.
type Problems []Problem

// Error renders one problem per line.
func (p Problems) Error() string {
	if len(p) == 0 {
		return ""
	}
	lines := make([]string, 0, len(p)+1)
	lines = append(lines, strconv.Itoa(len(p))+" graph problems:")
	for _, problem := range p {
		lines = append(lines, "  "+problem.Error())
	}
	return strings.Join(lines, "\n")
}

// --- Validation ----------------------------------------------------------

// Validate checks node identity, kinds, endpoints and evidence. It returns nil
// for a graph a consumer may read.
func (g Graph) Validate() Problems {
	var problems Problems
	nodes := make(map[string]Node, len(g.Nodes))
	for _, node := range g.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			problems = append(problems, Problem{Kind: InvalidNode, Subject: "-", Detail: "node has no id"})
			continue
		}
		if _, err := ParseNodeKind(string(node.Kind)); err != nil {
			problems = append(problems, Problem{Kind: InvalidNode, Subject: node.ID, Detail: err.Error()})
		}
		if _, ok := nodes[node.ID]; ok {
			problems = append(problems, Problem{Kind: DuplicateNode, Subject: node.ID, Detail: "declared more than once"})
			continue
		}
		nodes[node.ID] = node
	}

	seen := make(map[string]struct{}, len(g.Edges))
	for _, edge := range g.Edges {
		subject := edge.From + " -> " + edge.To
		if _, ok := nodes[edge.From]; !ok {
			problems = append(problems, Problem{Kind: MissingEndpoint, Subject: subject, Detail: "no node " + edge.From})
		}
		if _, ok := nodes[edge.To]; !ok {
			problems = append(problems, Problem{Kind: MissingEndpoint, Subject: subject, Detail: "no node " + edge.To})
		}
		if _, err := ParseEdgeKind(string(edge.Kind)); err != nil {
			problems = append(problems, Problem{Kind: InvalidEdge, Subject: subject, Detail: err.Error()})
		}
		if edge.Confidence < VerifiedStatic || edge.Confidence > Unknown {
			problems = append(problems, Problem{Kind: InvalidEdge, Subject: subject, Detail: "unknown confidence"})
		}
		if strings.TrimSpace(edge.Evidence) == "" {
			problems = append(problems, Problem{Kind: MissingEvidence, Subject: subject, Detail: "every edge records evidence"})
		}
		key := subject + " " + string(edge.Kind)
		if _, ok := seen[key]; ok {
			problems = append(problems, Problem{Kind: InvalidEdge, Subject: subject, Detail: "duplicate " + string(edge.Kind) + " edge"})
			continue
		}
		seen[key] = struct{}{}
	}

	if len(problems) == 0 {
		return nil
	}
	sort.SliceStable(problems, func(i, j int) bool {
		if problems[i].Kind != problems[j].Kind {
			return problems[i].Kind < problems[j].Kind
		}
		return problems[i].Subject < problems[j].Subject
	})
	return problems
}

// --- Errors --------------------------------------------------------------

// ValidationError names the field that broke a rule and the rule it broke.
type ValidationError struct {
	Field   string
	Problem string
}

// Error renders one line.
func (e *ValidationError) Error() string {
	return "intelligence: " + e.Field + ": " + e.Problem
}

var _ error = (*ValidationError)(nil)
