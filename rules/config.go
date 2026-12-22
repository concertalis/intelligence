package rules

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const maxConfigSize = 1 << 20

// The architecture rule IDs.
const (
	ruleLayerDependency      = "layer-dependency"
	ruleCircularDependency   = "circular-dependency"
	ruleGlobalService        = "global-service"
	ruleConstructorInjection = "constructor-injection"
	ruleMessageHandler       = "message-handler"
	ruleRouteSecurity        = "route-security"
)

var knownRuleIDs = map[string]struct{}{
	ruleLayerDependency:      {},
	ruleCircularDependency:   {},
	ruleGlobalService:        {},
	ruleConstructorInjection: {},
	ruleMessageHandler:       {},
	ruleRouteSecurity:        {},
}

// Config is a parsed architecture configuration. Parse and LoadFile return a
// validated Config; Check validates it again before checking.
//
//nolint:govet // fieldalignment: public field order is part of the API
type Config struct {
	Layers       map[string]Layer
	Exempt       []Exemption
	Rules        RuleToggles
	Suppressions []Suppression
}

// Layer is one architecture layer: the package patterns it owns and the layers
// it may depend on. A layer may always depend on itself.
type Layer struct {
	Packages    []string
	MayDependOn []string
}

// Exemption removes one package from the layer checks.
type Exemption struct {
	Package string
	Reason  string
}

// RuleToggles enables the optional architecture rules. Layer dependency checks
// are always enabled.
type RuleToggles struct {
	ForbidCircularDependencies   bool
	ForbidGlobalServices         bool
	RequireConstructorInjection  bool
	RequireHandlerForMessages    bool
	RequireExplicitRouteSecurity bool
}

type architectureDocument struct {
	Architecture *architectureSection `yaml:"architecture"`
}

//nolint:govet // fieldalignment: YAML document field order is part of the schema
type architectureSection struct {
	Layers       map[string]layerDocument `yaml:"layers"`
	Exempt       []exemptionDocument      `yaml:"exempt"`
	Rules        rulesDocument            `yaml:"rules"`
	Suppressions []suppressionDocument    `yaml:"suppressions"`
}

type layerDocument struct {
	Packages    []string `yaml:"packages"`
	MayDependOn []string `yaml:"may_depend_on"`
}

type exemptionDocument struct {
	Package string `yaml:"package"`
	Reason  string `yaml:"reason"`
}

type rulesDocument struct {
	ForbidCircularDependencies   bool `yaml:"forbid_circular_dependencies"`
	ForbidGlobalServices         bool `yaml:"forbid_global_services"`
	RequireConstructorInjection  bool `yaml:"require_constructor_injection"`
	RequireHandlerForMessages    bool `yaml:"require_handler_for_messages"`
	RequireExplicitRouteSecurity bool `yaml:"require_explicit_route_security"`
}

type suppressionDocument struct {
	Rule    string `yaml:"rule"`
	Package string `yaml:"package"`
	Reason  string `yaml:"reason"`
}

// Parse reads and validates an architecture YAML document of at most 1 MiB.
// Unknown fields, extra YAML documents, unknown layers and rules, overlapping
// layer patterns and an exemption or suppression without a reason are
// refused.
func Parse(data []byte) (Config, error) {
	if len(data) > maxConfigSize {
		return Config{}, fmt.Errorf("rules: architecture document is %d bytes; limit is %d", len(data), maxConfigSize)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var document architectureDocument
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return Config{}, errors.New("rules: architecture document is empty")
		}
		return Config{}, fmt.Errorf("rules: parse architecture document: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err == nil {
		return Config{}, errors.New("rules: architecture document has more than one YAML document")
	} else if !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("rules: parse trailing YAML: %w", err)
	}
	if document.Architecture == nil {
		return Config{}, errors.New("rules: architecture section is required")
	}
	config, err := convertDocument(document.Architecture)
	if err != nil {
		return Config{}, err
	}
	if err := validateConfig(config); err != nil {
		return Config{}, err
	}
	return config, nil
}

// LoadFile reads an architecture document from path, limited to 1 MiB, and
// parses it with Parse.
func LoadFile(path string) (Config, error) {
	file, err := os.Open(path) //nolint:gosec // LoadFile reads the architecture file named by its caller.
	if err != nil {
		return Config{}, fmt.Errorf("rules: open %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxConfigSize+1))
	if err != nil {
		return Config{}, fmt.Errorf("rules: read %s: %w", path, err)
	}
	if len(data) > maxConfigSize {
		return Config{}, fmt.Errorf("rules: %s exceeds the %d-byte limit", path, maxConfigSize)
	}
	config, err := Parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("rules: %s: %w", path, err)
	}
	return config, nil
}

func convertDocument(section *architectureSection) (Config, error) {
	config := Config{
		Layers: make(map[string]Layer, len(section.Layers)),
	}
	for name, layer := range section.Layers {
		config.Layers[name] = Layer{
			Packages:    slices.Clone(layer.Packages),
			MayDependOn: slices.Clone(layer.MayDependOn),
		}
	}
	for _, exemption := range section.Exempt {
		config.Exempt = append(config.Exempt, Exemption(exemption))
	}
	config.Rules = RuleToggles{
		ForbidCircularDependencies:   section.Rules.ForbidCircularDependencies,
		ForbidGlobalServices:         section.Rules.ForbidGlobalServices,
		RequireConstructorInjection:  section.Rules.RequireConstructorInjection,
		RequireHandlerForMessages:    section.Rules.RequireHandlerForMessages,
		RequireExplicitRouteSecurity: section.Rules.RequireExplicitRouteSecurity,
	}
	for _, suppression := range section.Suppressions {
		config.Suppressions = append(config.Suppressions, Suppression(suppression))
	}
	return config, nil
}

func validateConfig(config Config) error {
	layerNames := make([]string, 0, len(config.Layers))
	for name := range config.Layers {
		layerNames = append(layerNames, name)
	}
	slices.Sort(layerNames)
	for _, name := range layerNames {
		if name == "" || strings.TrimSpace(name) != name {
			return fmt.Errorf("rules: layer name %q is empty or has surrounding whitespace", name)
		}
		layer := config.Layers[name]
		for _, pattern := range layer.Packages {
			if _, _, ok := parsePattern(pattern); !ok {
				return fmt.Errorf("rules: layer %q: invalid package pattern %q", name, pattern)
			}
		}
	}
	for _, name := range layerNames {
		layer := config.Layers[name]
		for _, dependency := range layer.MayDependOn {
			if _, ok := config.Layers[dependency]; !ok {
				return fmt.Errorf("rules: layer %q may depend on unknown layer %q", name, dependency)
			}
		}
	}
	for i := 0; i < len(layerNames); i++ {
		left := config.Layers[layerNames[i]]
		for j := i + 1; j < len(layerNames); j++ {
			right := config.Layers[layerNames[j]]
			for _, leftPattern := range left.Packages {
				for _, rightPattern := range right.Packages {
					if patternsOverlap(leftPattern, rightPattern) {
						return fmt.Errorf(
							"rules: package patterns %q in layer %q and %q in layer %q match two layers",
							leftPattern, layerNames[i], rightPattern, layerNames[j],
						)
					}
				}
			}
		}
	}
	for _, exemption := range config.Exempt {
		if strings.TrimSpace(exemption.Package) == "" {
			return errors.New("rules: exemption has no package")
		}
		if strings.TrimSpace(exemption.Reason) == "" {
			return fmt.Errorf("rules: exemption for package %q has no reason", exemption.Package)
		}
	}
	for _, suppression := range config.Suppressions {
		if _, ok := knownRuleIDs[suppression.Rule]; !ok {
			return fmt.Errorf("rules: suppression names unknown rule %q", suppression.Rule)
		}
		if strings.TrimSpace(suppression.Package) == "" {
			return fmt.Errorf("rules: suppression for rule %q has no package", suppression.Rule)
		}
		if strings.TrimSpace(suppression.Reason) == "" {
			return fmt.Errorf("rules: suppression for rule %q on package %q has no reason", suppression.Rule, suppression.Package)
		}
	}
	return nil
}

func parsePattern(pattern string) (base string, wildcard, ok bool) {
	if pattern == "" || pattern != strings.TrimSpace(pattern) {
		return "", false, false
	}
	if base, ok = strings.CutSuffix(pattern, "/..."); ok {
		if base == "" || strings.HasSuffix(base, "/") ||
			strings.Contains(base, "...") || strings.ContainsAny(base, "*?") {
			return "", false, false
		}
		return base, true, true
	}
	if strings.Contains(pattern, "...") || strings.ContainsAny(pattern, "*?") || strings.HasSuffix(pattern, "/") {
		return "", false, false
	}
	return pattern, false, true
}

func patternsOverlap(left, right string) bool {
	leftBase, leftWildcard, leftOK := parsePattern(left)
	rightBase, rightWildcard, rightOK := parsePattern(right)
	if !leftOK || !rightOK {
		return false
	}
	switch {
	case !leftWildcard && !rightWildcard:
		return leftBase == rightBase
	case !leftWildcard && rightWildcard:
		return matchesPatternBase(leftBase, rightBase)
	case leftWildcard && !rightWildcard:
		return matchesPatternBase(rightBase, leftBase)
	default:
		return matchesPatternBase(leftBase, rightBase) || matchesPatternBase(rightBase, leftBase)
	}
}

func matchesPatternBase(pkg, base string) bool {
	return pkg == base || strings.HasPrefix(pkg, base+"/")
}

func matchesPattern(pattern, pkg string) bool {
	base, wildcard, ok := parsePattern(pattern)
	if !ok {
		return false
	}
	if !wildcard {
		return pkg == pattern
	}
	return matchesPatternBase(pkg, base)
}
