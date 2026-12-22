package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
)

const maxSourceBytes = 64 << 20

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type graphDocument struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	Nodes         []graphNode             `json:"nodes"`
	Edges         []graphEdge             `json:"edges"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type graphNode struct {
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Name          string                  `json:"name"`
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	SourceSpan    contracts.SourceSpan    `json:"source_span"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
}

type graphEdge struct {
	From       string `json:"from"`
	Kind       string `json:"kind"`
	To         string `json:"to"`
	Confidence string `json:"confidence"`
	Evidence   string `json:"evidence"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type configNode struct {
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Name          string                  `json:"name"`
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	SourceSpan    contracts.SourceSpan    `json:"source_span"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type kernelNode struct {
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Name          string                  `json:"name"`
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	SourceSpan    contracts.SourceSpan    `json:"source_span"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
	Requires      []string                `json:"requires"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type httpNode struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Name          string                  `json:"name"`
	Source        contracts.SourceSpan    `json:"source"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type httpGraphDocument struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	Nodes         []httpNode              `json:"nodes"`
	Edges         []graphEdge             `json:"edges"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type openAPINode struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Name          string                  `json:"name"`
	Source        contracts.SourceSpan    `json:"source"`
	ModuleVersion string                  `json:"module_version"`
	Revision      contracts.Revision      `json:"revision"`
}

//nolint:govet // fieldalignment: wire order mirrors the descriptor JSON
type validatorDescriptor struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Source        contracts.SourceSpan    `json:"source"`
}

type librettoDocument struct {
	SchemaVersion string         `json:"schema_version"`
	Nodes         []librettoNode `json:"nodes"`
	Edges         []librettoEdge `json:"edges"`
}

type librettoNode struct {
	SchemaVersion string               `json:"schema_version"`
	ID            string               `json:"id"`
	Kind          string               `json:"kind"`
	Name          string               `json:"name"`
	ModuleVersion string               `json:"module_version"`
	Revision      string               `json:"revision"`
	Span          contracts.SourceSpan `json:"span"`
}

type librettoEdge struct {
	From       string `json:"from"`
	Kind       string `json:"kind"`
	To         string `json:"to"`
	Confidence string `json:"confidence"`
	Evidence   string `json:"evidence"`
}

type nodeOptions struct {
	libretto   bool
	deriveName bool
}

func decodeJSON(data []byte, target any) error {
	if len(data) > maxSourceBytes {
		return fmt.Errorf("source is %d bytes; maximum is %d bytes", len(data), maxSourceBytes)
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return errors.New("source is null, not a descriptor document")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing data after JSON value")
		}
		return fmt.Errorf("trailing data after JSON value: %w", err)
	}
	return nil
}

func acceptVersion(version contracts.SchemaVersion, label string) error {
	if !intelligence.SchemaVersion().Accepts(version) {
		return fmt.Errorf("%s schema version %s is not accepted", label, version)
	}
	return nil
}

func parseVersion(text, label string) (contracts.SchemaVersion, error) {
	version, err := contracts.ParseSchemaVersion(text)
	if err != nil {
		return contracts.SchemaVersion{}, fmt.Errorf("%s schema version %q: %w", label, text, err)
	}
	if !intelligence.SchemaVersion().Accepts(version) {
		return contracts.SchemaVersion{}, fmt.Errorf("%s schema version %s is not accepted", label, version)
	}
	return version, nil
}

func makeNode(
	rawID, rawKind, rawName string,
	version contracts.SchemaVersion,
	span contracts.SourceSpan,
	moduleVersion string,
	revision contracts.Revision,
	options nodeOptions,
) (intelligence.Node, error) {
	kind, err := intelligence.ParseNodeKind(rawKind)
	if err != nil {
		return intelligence.Node{}, fmt.Errorf("node %q: %w", rawID, err)
	}
	if err := acceptVersion(version, "node "+rawID); err != nil {
		return intelligence.Node{}, err
	}

	id := rawID
	if options.libretto {
		if strings.TrimSpace(rawID) == "" {
			return intelligence.Node{}, errors.New("node has no id")
		}
		id = kind.IDPrefix() + ":" + rawID
	} else {
		prefix := kind.IDPrefix() + ":"
		if !strings.HasPrefix(rawID, prefix) {
			return intelligence.Node{}, fmt.Errorf("node %q has wrong ID prefix for kind %q; want prefix %q", rawID, kind, prefix)
		}
	}
	if err := span.Validate(); err != nil {
		return intelligence.Node{}, fmt.Errorf("node %q span: %w", id, err)
	}

	name := rawName
	if options.deriveName {
		_, after, ok := strings.Cut(id, ":")
		if !ok {
			return intelligence.Node{}, fmt.Errorf("validator node %q has no name after its colon", id)
		}
		name = after
	}
	return intelligence.Node{
		ID:            id,
		Kind:          kind,
		Name:          name,
		SchemaVersion: version,
		SourceSpan:    span,
		ModuleVersion: moduleVersion,
		Revision:      revision,
	}, nil
}

func makeEdge(from, rawKind, to, rawConfidence, evidence string) (intelligence.Edge, error) {
	kind, err := intelligence.ParseEdgeKind(rawKind)
	if err != nil {
		return intelligence.Edge{}, fmt.Errorf("edge %s -> %s: %w", from, to, err)
	}
	confidence, err := intelligence.ParseConfidence(rawConfidence)
	if err != nil {
		return intelligence.Edge{}, fmt.Errorf("edge %s -> %s: %w", from, to, err)
	}
	if strings.TrimSpace(evidence) == "" {
		return intelligence.Edge{}, fmt.Errorf("edge %s -> %s: evidence is empty", from, to)
	}
	return intelligence.Edge{
		From:       from,
		Kind:       kind,
		To:         to,
		Confidence: confidence,
		Evidence:   evidence,
	}, nil
}

func validateGraph(nodes []intelligence.Node, edges []intelligence.Edge) (intelligence.Graph, error) {
	if nodes == nil {
		nodes = []intelligence.Node{}
	}
	if edges == nil {
		edges = []intelligence.Edge{}
	}
	graph := intelligence.Graph{Nodes: nodes, Edges: edges}
	if problems := graph.Validate(); problems != nil {
		return intelligence.Graph{}, problems
	}
	return graph, nil
}

func loadGraphDocument(data []byte) (intelligence.Graph, error) {
	var document graphDocument
	if err := decodeJSON(data, &document); err != nil {
		return intelligence.Graph{}, err
	}
	if err := acceptVersion(document.SchemaVersion, "document"); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(document.Nodes))
	for _, raw := range document.Nodes {
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, raw.SchemaVersion, raw.SourceSpan, raw.ModuleVersion, raw.Revision, nodeOptions{})
		if err != nil {
			return intelligence.Graph{}, err
		}
		nodes = append(nodes, node)
	}
	edges := make([]intelligence.Edge, 0, len(document.Edges))
	for _, raw := range document.Edges {
		edge, err := makeEdge(raw.From, raw.Kind, raw.To, raw.Confidence, raw.Evidence)
		if err != nil {
			return intelligence.Graph{}, err
		}
		edges = append(edges, edge)
	}
	return validateGraph(nodes, edges)
}

func loadConfig(data []byte) (intelligence.Graph, error) {
	var entries []configNode
	if err := decodeJSON(data, &entries); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(entries))
	for _, raw := range entries {
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, raw.SchemaVersion, raw.SourceSpan, raw.ModuleVersion, raw.Revision, nodeOptions{})
		if err != nil {
			return intelligence.Graph{}, err
		}
		nodes = append(nodes, node)
	}
	return validateGraph(nodes, nil)
}

func loadKernel(data []byte) (intelligence.Graph, error) {
	var entries []kernelNode
	if err := decodeJSON(data, &entries); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(entries))
	edges := make([]intelligence.Edge, 0)
	for _, raw := range entries {
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, raw.SchemaVersion, raw.SourceSpan, raw.ModuleVersion, raw.Revision, nodeOptions{})
		if err != nil {
			return intelligence.Graph{}, err
		}
		nodes = append(nodes, node)
		for _, required := range raw.Requires {
			edges = append(edges, intelligence.Edge{
				From:       node.ID,
				Kind:       intelligence.EdgeReferences,
				To:         intelligence.NodeBundle.IDPrefix() + ":" + required,
				Confidence: intelligence.Declared,
				Evidence:   fmt.Sprintf("%s:%d: %s requires %s", node.SourceSpan.File, node.SourceSpan.StartLine, node.Name, required),
			})
		}
	}
	return validateGraph(nodes, edges)
}

func loadHTTP(data []byte) (intelligence.Graph, error) {
	if len(data) > maxSourceBytes {
		return intelligence.Graph{}, fmt.Errorf("source is %d bytes; maximum is %d bytes", len(data), maxSourceBytes)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return loadHTTPGraph(data)
	}
	var entries []httpNode
	if err := decodeJSON(data, &entries); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(entries))
	for _, raw := range entries {
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, raw.SchemaVersion, raw.Source, raw.ModuleVersion, raw.Revision, nodeOptions{})
		if err != nil {
			return intelligence.Graph{}, err
		}
		nodes = append(nodes, node)
	}
	return validateGraph(nodes, nil)
}

func loadHTTPGraph(data []byte) (intelligence.Graph, error) {
	var document httpGraphDocument
	if err := decodeJSON(data, &document); err != nil {
		return intelligence.Graph{}, err
	}
	if err := acceptVersion(document.SchemaVersion, "document"); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(document.Nodes))
	for _, raw := range document.Nodes {
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, raw.SchemaVersion, raw.Source, raw.ModuleVersion, raw.Revision, nodeOptions{})
		if err != nil {
			return intelligence.Graph{}, err
		}
		nodes = append(nodes, node)
	}
	edges := make([]intelligence.Edge, 0, len(document.Edges))
	for _, raw := range document.Edges {
		edge, err := makeEdge(raw.From, raw.Kind, raw.To, raw.Confidence, raw.Evidence)
		if err != nil {
			return intelligence.Graph{}, err
		}
		edges = append(edges, edge)
	}
	return validateGraph(nodes, edges)
}

func loadOpenAPI(data []byte) (intelligence.Graph, error) {
	var entries []openAPINode
	if err := decodeJSON(data, &entries); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(entries))
	for _, raw := range entries {
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, raw.SchemaVersion, raw.Source, raw.ModuleVersion, raw.Revision, nodeOptions{})
		if err != nil {
			return intelligence.Graph{}, err
		}
		nodes = append(nodes, node)
	}
	return validateGraph(nodes, nil)
}

func loadValidator(data []byte) (intelligence.Graph, error) {
	var raw validatorDescriptor
	if err := decodeJSON(data, &raw); err != nil {
		return intelligence.Graph{}, err
	}
	node, err := makeNode(raw.ID, raw.Kind, "", raw.SchemaVersion, raw.Source, "", "", nodeOptions{deriveName: true})
	if err != nil {
		return intelligence.Graph{}, err
	}
	return validateGraph([]intelligence.Node{node}, nil)
}

func loadLibretto(data []byte) (intelligence.Graph, error) {
	var document librettoDocument
	if err := decodeJSON(data, &document); err != nil {
		return intelligence.Graph{}, err
	}
	if _, err := parseVersion(document.SchemaVersion, "document"); err != nil {
		return intelligence.Graph{}, err
	}
	nodes := make([]intelligence.Node, 0, len(document.Nodes))
	ids := make(map[string]string, len(document.Nodes))
	for _, raw := range document.Nodes {
		version, err := parseVersion(raw.SchemaVersion, "node "+raw.ID)
		if err != nil {
			return intelligence.Graph{}, err
		}
		node, err := makeNode(raw.ID, raw.Kind, raw.Name, version, raw.Span, raw.ModuleVersion, contracts.Revision(raw.Revision), nodeOptions{libretto: true})
		if err != nil {
			return intelligence.Graph{}, err
		}
		if _, duplicate := ids[raw.ID]; duplicate {
			return intelligence.Graph{}, fmt.Errorf("duplicate node id %q", raw.ID)
		}
		nodes = append(nodes, node)
		ids[raw.ID] = node.ID
	}
	edges := make([]intelligence.Edge, 0, len(document.Edges))
	for _, raw := range document.Edges {
		from, ok := ids[raw.From]
		if !ok {
			return intelligence.Graph{}, fmt.Errorf("edge endpoint %q names no node", raw.From)
		}
		to, ok := ids[raw.To]
		if !ok {
			return intelligence.Graph{}, fmt.Errorf("edge endpoint %q names no node", raw.To)
		}
		edge, err := makeEdge(from, raw.Kind, to, raw.Confidence, raw.Evidence)
		if err != nil {
			return intelligence.Graph{}, err
		}
		edges = append(edges, edge)
	}
	return validateGraph(nodes, edges)
}
