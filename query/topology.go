package query

import (
	"sort"

	"github.com/concertalis/intelligence"
)

func sortTopologyItems(items []Item) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Node.ID != items[j].Node.ID {
			return items[i].Node.ID < items[j].Node.ID
		}
		if items[i].Edge == nil || items[j].Edge == nil {
			return items[i].Edge != nil && items[j].Edge == nil
		}
		return edgeKeyLess(*items[i].Edge, *items[j].Edge)
	})
}

// MessageTopology returns publishers, handlers and consumers for each message
// or event node, ordered and paged by message node ID. Connected publishes,
// handles and consumes edges count in either direction. A graph with no
// message or event nodes returns an empty result, not an error, and its
// coverage names the missing messages.
func (index *Index) MessageTopology(opts Options) (TopologyResult, error) {
	depth, pageSize, err := resolveOptions(opts)
	if err != nil {
		return TopologyResult{}, err
	}
	offset, err := index.resolveCursor(opts.Cursor, queryMessageTopology, nil, depth, pageSize)
	if err != nil {
		return TopologyResult{}, err
	}
	page, start, end, err := index.paginate(queryMessageTopology, nil, depth, pageSize, offset, len(index.messages), false, false)
	if err != nil {
		return TopologyResult{}, err
	}
	topologies := make([]MessageTopology, 0, end-start)
	for _, messageID := range index.messages[start:end] {
		entry := MessageTopology{
			Message:    index.nodes[messageID],
			Publishers: []Item{},
			Handlers:   []Item{},
			Consumers:  []Item{},
		}
		seen := make(map[int]struct{})
		add := func(edgeIndex int) {
			if _, ok := seen[edgeIndex]; ok {
				return
			}
			seen[edgeIndex] = struct{}{}
			edge := index.edges[edgeIndex]
			if edge.Kind != intelligence.EdgePublishes && edge.Kind != intelligence.EdgeHandles && edge.Kind != intelligence.EdgeConsumes {
				return
			}
			other := edge.From
			if edge.From == messageID {
				other = edge.To
			}
			if other == messageID {
				return
			}
			edgeCopy := edge
			item := Item{Node: index.nodes[other], Distance: 1, Edge: &edgeCopy}
			switch edge.Kind {
			case intelligence.EdgePublishes:
				entry.Publishers = append(entry.Publishers, item)
			case intelligence.EdgeHandles:
				entry.Handlers = append(entry.Handlers, item)
			case intelligence.EdgeConsumes:
				entry.Consumers = append(entry.Consumers, item)
			}
		}
		for _, edgeIndex := range index.incoming[messageID] {
			add(edgeIndex)
		}
		for _, edgeIndex := range index.outgoing[messageID] {
			add(edgeIndex)
		}
		sortTopologyItems(entry.Publishers)
		sortTopologyItems(entry.Handlers)
		sortTopologyItems(entry.Consumers)
		topologies = append(topologies, entry)
	}
	if len(index.messages) == 0 {
		page.Coverage = withGaps(page.Coverage, "the graph has no message or event nodes, so message topology is unknown")
	}
	return TopologyResult{Page: page, Messages: topologies}, nil
}
