// Package query answers bounded questions about an intelligence snapshot.
//
// Every query validates its depth, page size and cursor, walks at most
// MaxVisited nodes, and returns items ordered by distance and then node ID.
// Each item carries a pointer to the edge that discovered it. Query results are
// slices of the snapshot graph; the input snapshot is never modified and an
// Index is safe for concurrent use.
package query

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/concertalis/intelligence"
)

// Default and maximum query bounds.
const (
	// DefaultDepth is used when Options.Depth is zero.
	DefaultDepth = 3
	// MaxDepth is the largest accepted Options.Depth.
	MaxDepth = 32
	// DefaultPageSize is used when Options.PageSize is zero.
	DefaultPageSize = 100
	// MaxPageSize is the largest accepted Options.PageSize.
	MaxPageSize = 1000
	// MaxVisited bounds the distinct nodes one traversal visits, including
	// the start or root node.
	MaxVisited = 10000
)

// Coverage says whether the graph a snapshot came from is complete and names
// what is missing when it is not. Every query result repeats the coverage given
// to New. RouteTrace, MessageTopology and AffectedTests also mark it incomplete
// and add a reason when the graph lacks the data they need.
//
//nolint:govet // fieldalignment: public field order is part of the API
type Coverage struct {
	Complete bool
	Reasons  []string
}

// Options bounds a query and selects a page. Depth and PageSize zero mean the
// package defaults; negative or over-limit values are errors. Cursor is empty
// for the first page and otherwise the NextCursor value of the previous page.
//
//nolint:govet // fieldalignment: public field order is part of the API
type Options struct {
	Depth    int
	PageSize int
	Cursor   string
}

// Item is one node a query returned with its distance from the start and the
// edge that led to it. Edge is nil only at distance 0: the RouteTrace route, or
// the changed test itself in AffectedTests.
//
//nolint:govet // fieldalignment: public field order is part of the API
type Item struct {
	Node     intelligence.Node
	Distance int
	Edge     *intelligence.Edge
}

// Page holds the pagination and truncation fields every query result shares.
//
//nolint:govet // fieldalignment: public field order is part of the API
type Page struct {
	Coverage         Coverage
	NextCursor       string
	Truncated        bool
	TruncatedByDepth bool
	TruncatedBySize  bool
}

// Result is a page of traversed items.
type Result struct {
	Page
	Items []Item
}

// Direction selects outgoing or incoming edges for Dependencies.
type Direction string

// The dependency directions.
const (
	// Forward follows outgoing edges.
	Forward Direction = "forward"
	// Reverse follows incoming edges.
	Reverse Direction = "reverse"
)

// NodeKindCount is the number of nodes of one kind.
type NodeKindCount struct {
	Kind  intelligence.NodeKind
	Count int
}

// EdgeKindCount is the number of edges of one kind.
type EdgeKindCount struct {
	Kind  intelligence.EdgeKind
	Count int
}

// OverviewResult is the graph overview. Counts are complete across the whole
// snapshot; Packages is the sorted package IDs for the requested page.
type OverviewResult struct {
	Page
	NodeCounts []NodeKindCount
	EdgeCounts []EdgeKindCount
	Packages   []string
}

// MessageTopology lists the publishers, handlers and consumers connected to
// one message or event node, each item carrying the connecting edge. Each list
// is sorted by participant node ID.
type MessageTopology struct {
	Message    intelligence.Node
	Publishers []Item
	Handlers   []Item
	Consumers  []Item
}

// TopologyResult is a page of message topologies ordered and paged by message
// or event node ID.
type TopologyResult struct {
	Page
	Messages []MessageTopology
}

// Selection says whether the affected tests are only candidates or every test
// node in the graph.
type Selection string

// The test selection values.
const (
	// SelectionCandidate means the caller should treat the selection as
	// candidates; it is not exhaustive.
	SelectionCandidate Selection = "candidate"
	// SelectionExhaustive means coverage is complete, the graph has test
	// nodes and the full selection across all pages contains all of them.
	SelectionExhaustive Selection = "exhaustive"
)

// AffectedTestsResult is a page of tests affected by a change. Selection is
// computed over the full result across all pages.
type AffectedTestsResult struct {
	Page
	Selection Selection
	Tests     []Item
}

// Index is an immutable query index over one validated snapshot.
type Index struct {
	snapshotHash string
	coverage     Coverage

	nodes    map[string]intelligence.Node
	edges    []intelligence.Edge
	outgoing map[string][]int
	incoming map[string][]int

	nodeCounts []NodeKindCount
	edgeCounts []EdgeKindCount
	packages   []string
	messages   []string
	testIDs    []string
}

// New validates snapshot's graph, requires a non-empty snapshot hash and
// copies coverage, the graph and its slices. It does not modify snapshot.
func New(snapshot intelligence.Snapshot, coverage Coverage) (*Index, error) {
	if problems := snapshot.Graph.Validate(); problems != nil {
		return nil, fmt.Errorf("query: snapshot graph is invalid: %w", problems)
	}
	if strings.TrimSpace(snapshot.Hash) == "" {
		return nil, errors.New("query: snapshot hash is required")
	}

	index := &Index{
		snapshotHash: snapshot.Hash,
		coverage:     cloneCoverage(coverage),
		nodes:        make(map[string]intelligence.Node, len(snapshot.Graph.Nodes)),
		edges:        append([]intelligence.Edge(nil), snapshot.Graph.Edges...),
		outgoing:     make(map[string][]int, len(snapshot.Graph.Nodes)),
		incoming:     make(map[string][]int, len(snapshot.Graph.Nodes)),
	}
	nodeCounts := make(map[intelligence.NodeKind]int)
	for _, node := range snapshot.Graph.Nodes {
		index.nodes[node.ID] = node
		nodeCounts[node.Kind]++
		switch node.Kind {
		case intelligence.NodePackage:
			index.packages = append(index.packages, node.ID)
		case intelligence.NodeMessage, intelligence.NodeEvent:
			index.messages = append(index.messages, node.ID)
		case intelligence.NodeTest:
			index.testIDs = append(index.testIDs, node.ID)
		}
	}
	sort.Strings(index.packages)
	sort.Strings(index.messages)
	sort.Strings(index.testIDs)

	edgeCounts := make(map[intelligence.EdgeKind]int)
	for i, edge := range index.edges {
		edgeCounts[edge.Kind]++
		index.outgoing[edge.From] = append(index.outgoing[edge.From], i)
		index.incoming[edge.To] = append(index.incoming[edge.To], i)
	}
	index.nodeCounts = sortedNodeCounts(nodeCounts)
	index.edgeCounts = sortedEdgeCounts(edgeCounts)
	return index, nil
}

func cloneCoverage(coverage Coverage) Coverage {
	out := Coverage{Complete: coverage.Complete}
	if coverage.Reasons != nil {
		out.Reasons = make([]string, len(coverage.Reasons))
		copy(out.Reasons, coverage.Reasons)
	}
	return out
}

// withGaps returns coverage marked incomplete with each gap added once. It
// returns coverage unchanged when there are no gaps.
func withGaps(coverage Coverage, gaps ...string) Coverage {
	out := cloneCoverage(coverage)
	for _, gap := range gaps {
		out.Complete = false
		if !slices.Contains(out.Reasons, gap) {
			out.Reasons = append(out.Reasons, gap)
		}
	}
	return out
}

func sortedNodeCounts(counts map[intelligence.NodeKind]int) []NodeKindCount {
	kinds := make([]intelligence.NodeKind, 0, len(counts))
	for kind := range counts {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	out := make([]NodeKindCount, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, NodeKindCount{Kind: kind, Count: counts[kind]})
	}
	return out
}

func sortedEdgeCounts(counts map[intelligence.EdgeKind]int) []EdgeKindCount {
	kinds := make([]intelligence.EdgeKind, 0, len(counts))
	for kind := range counts {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	out := make([]EdgeKindCount, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, EdgeKindCount{Kind: kind, Count: counts[kind]})
	}
	return out
}

// The query names bound into cursors.
const (
	queryOverview        = "overview"
	queryDependencies    = "dependencies"
	queryRouteTrace      = "route-trace"
	queryMessageTopology = "message-topology"
	queryImpact          = "impact"
	queryAffectedTests   = "affected-tests"
)

func resolveOptions(opts Options) (depth, pageSize int, err error) {
	if opts.Depth < 0 {
		return 0, 0, fmt.Errorf("query: depth %d is negative", opts.Depth)
	}
	if opts.Depth > MaxDepth {
		return 0, 0, fmt.Errorf("query: depth %d exceeds maximum %d", opts.Depth, MaxDepth)
	}
	depth = opts.Depth
	if depth == 0 {
		depth = DefaultDepth
	}
	if opts.PageSize < 0 {
		return 0, 0, fmt.Errorf("query: page size %d is negative", opts.PageSize)
	}
	if opts.PageSize > MaxPageSize {
		return 0, 0, fmt.Errorf("query: page size %d exceeds maximum %d", opts.PageSize, MaxPageSize)
	}
	pageSize = opts.PageSize
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	return depth, pageSize, nil
}

type cursorEnvelope struct {
	Snapshot         string   `json:"snapshot"`
	Query            string   `json:"query"`
	Checksum         string   `json:"checksum"`
	CoverageReasons  []string `json:"coverage_reasons"`
	Args             []string `json:"args,omitempty"`
	Depth            int      `json:"depth"`
	PageSize         int      `json:"page_size"`
	Offset           int      `json:"offset"`
	CoverageComplete bool     `json:"coverage_complete"`
}

func (env cursorEnvelope) checksum() (string, error) {
	env.Checksum = ""
	if len(env.CoverageReasons) == 0 {
		env.CoverageReasons = nil
	}
	if len(env.Args) == 0 {
		env.Args = nil
	}
	encoded, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (index *Index) makeCursor(queryName string, args []string, depth, pageSize, offset int) (string, error) {
	env := cursorEnvelope{
		Snapshot:         index.snapshotHash,
		CoverageComplete: index.coverage.Complete,
		CoverageReasons:  index.coverage.Reasons,
		Query:            queryName,
		Args:             args,
		Depth:            depth,
		PageSize:         pageSize,
		Offset:           offset,
	}
	checksum, err := env.checksum()
	if err != nil {
		return "", fmt.Errorf("query: encode cursor checksum: %w", err)
	}
	env.Checksum = checksum
	encoded, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("query: encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

func (index *Index) resolveCursor(cursor, queryName string, args []string, depth, pageSize int) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, fmt.Errorf("query: malformed cursor: %w", err)
	}
	var env cursorEnvelope
	if err = json.Unmarshal(raw, &env); err != nil {
		return 0, fmt.Errorf("query: malformed cursor: %w", err)
	}
	got := env.Checksum
	env.Checksum = ""
	want, err := env.checksum()
	if err != nil {
		return 0, fmt.Errorf("query: cursor checksum: %w", err)
	}
	if len(got) != len(want) || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return 0, errors.New("query: cursor checksum mismatch")
	}
	if env.Snapshot != index.snapshotHash {
		return 0, errors.New("query: cursor belongs to another snapshot")
	}
	if env.CoverageComplete != index.coverage.Complete || !slices.Equal(env.CoverageReasons, index.coverage.Reasons) {
		return 0, errors.New("query: cursor belongs to another coverage")
	}
	if env.Query != queryName {
		return 0, errors.New("query: cursor belongs to another query")
	}
	if !slices.Equal(env.Args, args) {
		return 0, errors.New("query: cursor belongs to another query argument set")
	}
	if env.Depth != depth {
		return 0, errors.New("query: cursor belongs to another depth")
	}
	if env.PageSize != pageSize {
		return 0, errors.New("query: cursor belongs to another page size")
	}
	if env.Offset < 0 {
		return 0, errors.New("query: cursor offset is negative")
	}
	return env.Offset, nil
}

func cloneItems(items []Item, start, end int) []Item {
	out := make([]Item, end-start)
	copy(out, items[start:end])
	return out
}

func (index *Index) paginate(queryName string, args []string, depth, pageSize, offset, total int, truncatedByDepth, visitCapHit bool) (Page, int, int, error) {
	if offset < 0 || offset > total {
		return Page{}, 0, 0, fmt.Errorf("query: cursor offset %d is outside %d items", offset, total)
	}
	end := min(offset+pageSize, total)
	more := end < total
	nextCursor := ""
	if more {
		var err error
		nextCursor, err = index.makeCursor(queryName, args, depth, pageSize, end)
		if err != nil {
			return Page{}, 0, 0, err
		}
	}
	page := Page{
		Coverage:         cloneCoverage(index.coverage),
		NextCursor:       nextCursor,
		TruncatedByDepth: truncatedByDepth,
		TruncatedBySize:  visitCapHit || more,
	}
	page.Truncated = page.TruncatedByDepth || page.TruncatedBySize
	return page, offset, end, nil
}

func cloneNodeCounts(counts []NodeKindCount) []NodeKindCount {
	out := make([]NodeKindCount, len(counts))
	copy(out, counts)
	return out
}

func cloneEdgeCounts(counts []EdgeKindCount) []EdgeKindCount {
	out := make([]EdgeKindCount, len(counts))
	copy(out, counts)
	return out
}

func unknownNodeError(nodeID string) error {
	return fmt.Errorf("query: unknown node %q", nodeID)
}
