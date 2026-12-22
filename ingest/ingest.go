// Package ingest reads component descriptor documents into intelligence
// graphs and merges graphs deterministically.
//
// The caller names each source's component; ingestion never guesses the format
// from the content. A malformed source contributes one entry to Result.Errors
// and adds nothing to the graph, while the other sources still load. The
// returned error is reserved for an invalid call, such as an unknown component.
package ingest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/concertalis/intelligence"
)

// Component names a descriptor format understood by ingestion.
type Component string

// The descriptor components understood by ingestion.
const (
	ComponentConfig    Component = "config"
	ComponentConsole   Component = "console"
	ComponentContainer Component = "container"
	ComponentHTTP      Component = "http"
	ComponentKernel    Component = "kernel"
	ComponentLibretto  Component = "libretto"
	ComponentOpenAPI   Component = "openapi"
	ComponentStaffetta Component = "staffetta"
	ComponentValidator Component = "validator"
)

// Source is one descriptor document named by its component and file name.
type Source struct {
	Component Component
	Name      string
	Data      []byte
}

// Result is an ingestion or merge result: the graph and any source errors.
type Result struct {
	Graph  intelligence.Graph
	Errors []error
}

// Load reads descriptor sources into one graph.
//
// An unknown component is an invalid call: Load returns an error and no graph.
// Each bad source appends one error naming the source to Result.Errors and
// contributes nothing; the valid sources are merged into the result graph.
func Load(sources ...Source) (Result, error) {
	for _, source := range sources {
		if !knownComponent(source.Component) {
			return Result{}, fmt.Errorf("ingest: unknown component %q", source.Component)
		}
	}

	graphs := make([]intelligence.Graph, 0, len(sources))
	errs := make([]error, 0)
	for _, source := range sources {
		graph, err := loadSource(source)
		if err != nil {
			errs = append(errs, fmt.Errorf("ingest: %s (%s): %w", sourceLabel(source), source.Component, err))
			continue
		}
		graphs = append(graphs, graph)
	}

	merged, err := Merge(graphs...)
	if err != nil {
		return Result{}, err
	}
	errs = append(errs, merged.Errors...)
	sortErrors(errs)
	return Result{Graph: merged.Graph, Errors: errs}, nil
}

func knownComponent(component Component) bool {
	switch component {
	case ComponentConfig, ComponentConsole, ComponentContainer, ComponentHTTP,
		ComponentKernel, ComponentLibretto, ComponentOpenAPI, ComponentStaffetta, ComponentValidator:
		return true
	default:
		return false
	}
}

func sourceLabel(source Source) string {
	if source.Name == "" {
		return "<unnamed>"
	}
	return source.Name
}

func loadSource(source Source) (intelligence.Graph, error) {
	switch source.Component {
	case ComponentContainer, ComponentConsole, ComponentStaffetta:
		return loadGraphDocument(source.Data)
	case ComponentConfig:
		return loadConfig(source.Data)
	case ComponentKernel:
		return loadKernel(source.Data)
	case ComponentHTTP:
		return loadHTTP(source.Data)
	case ComponentOpenAPI:
		return loadOpenAPI(source.Data)
	case ComponentValidator:
		return loadValidator(source.Data)
	case ComponentLibretto:
		return loadLibretto(source.Data)
	default:
		return intelligence.Graph{}, fmt.Errorf("unknown component %q", source.Component)
	}
}

func sortErrors(errs []error) {
	slices.SortFunc(errs, func(left, right error) int {
		return strings.Compare(left.Error(), right.Error())
	})
}
