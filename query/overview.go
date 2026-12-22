package query

// Overview returns complete node and edge counts per kind, sorted by kind, and
// the sorted package IDs for one page. Depth is validated and bound into the
// cursor, and only packages are paged.
func (index *Index) Overview(opts Options) (OverviewResult, error) {
	depth, pageSize, err := resolveOptions(opts)
	if err != nil {
		return OverviewResult{}, err
	}
	offset, err := index.resolveCursor(opts.Cursor, queryOverview, nil, depth, pageSize)
	if err != nil {
		return OverviewResult{}, err
	}
	page, start, end, err := index.paginate(queryOverview, nil, depth, pageSize, offset, len(index.packages), false, false)
	if err != nil {
		return OverviewResult{}, err
	}
	packages := make([]string, end-start)
	copy(packages, index.packages[start:end])
	return OverviewResult{
		Page:       page,
		NodeCounts: cloneNodeCounts(index.nodeCounts),
		EdgeCounts: cloneEdgeCounts(index.edgeCounts),
		Packages:   packages,
	}, nil
}
