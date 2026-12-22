package intelligence

import (
	"sort"
	"strconv"
	"strings"

	"github.com/concertalis/contracts"
)

// Node is one entity in the graph.
//
// ID, kind and name are the v0.1.0 fields. SchemaVersion, SourceSpan,
// ModuleVersion and Revision were added for extractors that can supply the
// analysis target and declaration site; a zero span or empty version still
// means unknown.
//
//nolint:govet // fieldalignment: the wire order is the contract
type Node struct {
	ID            string                  `json:"id"`
	Kind          NodeKind                `json:"kind"`
	Name          string                  `json:"name"`
	SchemaVersion contracts.SchemaVersion `json:"schema_version,omitzero"`
	SourceSpan    contracts.SourceSpan    `json:"source_span,omitzero"`
	ModuleVersion string                  `json:"module_version,omitzero"`
	Revision      contracts.Revision      `json:"revision,omitzero"`
}

// Edge is one relationship, with the evidence that supports it.
//
// From, kind, to, confidence and evidence read as one sentence; the type is
// small and not hot.
//
//nolint:govet // fieldalignment
type Edge struct {
	From       string     `json:"from"`
	Kind       EdgeKind   `json:"kind"`
	To         string     `json:"to"`
	Confidence Confidence `json:"confidence"`
	Evidence   string     `json:"evidence"`
}

// Graph is a set of nodes and edges.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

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
