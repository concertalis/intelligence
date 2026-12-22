package intelligence

import (
	"strconv"
	"strings"

	"github.com/concertalis/contracts"
)

// SchemaVersion returns the graph schema version this package defines. A
// major-only version marshals as the JSON number 1.
func SchemaVersion() contracts.SchemaVersion {
	return contracts.SchemaVersion{Major: 1}
}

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

// IDPrefix returns the kind-prefix used at the start of a node ID: the kind
// literal lowercased with spaces replaced by hyphens.
func (k NodeKind) IDPrefix() string {
	return strings.ReplaceAll(strings.ToLower(string(k)), " ", "-")
}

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

// Confidence says how a relationship was established.
type Confidence uint8

// The five confidence categories, in the order specification section 12.1
// lists them. The numeric values are for storage and parsing, not for
// comparison.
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

// MarshalJSON writes the name ParseConfidence reads.
func (c Confidence) MarshalJSON() ([]byte, error) {
	if c < VerifiedStatic || c > Unknown {
		return nil, &ValidationError{Field: "edge.confidence", Problem: "unknown confidence"}
	}
	return []byte(strconv.Quote(c.String())), nil
}

// UnmarshalJSON reads the name ParseConfidence reads.
func (c *Confidence) UnmarshalJSON(data []byte) error {
	text := string(data)
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		unquoted, err := strconv.Unquote(text)
		if err != nil {
			return &ValidationError{Field: "edge.confidence", Problem: "invalid JSON string"}
		}
		text = unquoted
	}
	parsed, err := ParseConfidence(text)
	if err != nil {
		return err
	}
	*c = parsed
	return nil
}

// SchemaNodeKind describes one node kind and the ID prefix derived from it.
type SchemaNodeKind struct {
	Kind     NodeKind `json:"kind"`
	IDPrefix string   `json:"id_prefix"`
}

// SchemaDocument is the machine-readable description of the graph vocabulary.
// Slices are in canonical order and contain no maps, so marshalling the
// document is byte-stable.
//
//nolint:govet // fieldalignment: the wire order is the contract
type SchemaDocument struct {
	SchemaVersion        contracts.SchemaVersion `json:"schema_version"`
	NodeKinds            []SchemaNodeKind        `json:"node_kinds"`
	EdgeKinds            []EdgeKind              `json:"edge_kinds"`
	ConfidenceCategories []string                `json:"confidence_categories"`
	ProblemKinds         []string                `json:"problem_kinds"`
}

// Schema returns the graph vocabulary document for this package.
func Schema() SchemaDocument {
	nodes := make([]SchemaNodeKind, 0, len(nodeKinds))
	for _, kind := range nodeKinds {
		nodes = append(nodes, SchemaNodeKind{Kind: kind, IDPrefix: kind.IDPrefix()})
	}
	edgeList := make([]EdgeKind, len(edgeKinds))
	copy(edgeList, edgeKinds)
	confidenceList := []string{
		VerifiedStatic.String(),
		Declared.String(),
		ObservedRuntime.String(),
		Inferred.String(),
		Unknown.String(),
	}
	problemList := []string{
		InvalidNode.String(),
		DuplicateNode.String(),
		InvalidEdge.String(),
		MissingEndpoint.String(),
		MissingEvidence.String(),
	}
	return SchemaDocument{
		SchemaVersion:        SchemaVersion(),
		NodeKinds:            nodes,
		EdgeKinds:            edgeList,
		ConfidenceCategories: confidenceList,
		ProblemKinds:         problemList,
	}
}
