// Package rules loads an architecture configuration and checks it against an
// intelligence snapshot.
//
// An enabled rule reports pass, violation or unknown. Violations carry evidence
// and stay in the report even when a suppression matches them. A rule that
// cannot be proven from the graph reports unknown with a reason naming what is
// missing; incomplete analysis coverage never turns a rule into a pass.
package rules

import (
	"strconv"

	"github.com/concertalis/intelligence"
)

// Status is the outcome of one architecture rule.
type Status string

// Rule result statuses.
const (
	// StatusPass means the rule was checked over complete coverage and found no violation.
	StatusPass Status = "pass"
	// StatusViolation means the rule found at least one violation.
	StatusViolation Status = "violation"
	// StatusUnknown means the graph or coverage cannot prove the rule.
	StatusUnknown Status = "unknown"
)

// Severity is the severity of a finding.
type Severity string

// Finding severities.
const (
	// SeverityError marks a rule violation.
	SeverityError Severity = "error"
	// SeverityWarning marks an unmatched suppression.
	SeverityWarning Severity = "warning"
)

// Suppression is a configured suppression and the reason it was accepted.
type Suppression struct {
	Rule    string
	Package string
	Reason  string
}

// Finding is one rule violation or report warning.
//
//nolint:govet // fieldalignment: public field order is part of the API
type Finding struct {
	Rule        string
	Severity    Severity
	Message     string
	Evidence    []string
	Package     string
	Suppression *Suppression
}

// RuleResult is the outcome of one enabled rule. Reason says what could not be
// checked. It is set for every unknown rule, and for a violation found while part
// of the rule could not be checked.
type RuleResult struct {
	Rule     string
	Status   Status
	Reason   string
	Findings []Finding
}

// Report is the result of checking an architecture configuration.
type Report struct {
	Rules    []RuleResult
	Warnings []Finding
}

// ShouldFail reports whether a rule is a violation with at least one
// unsuppressed finding. Unknown rules, suppressed findings and warnings never
// make it true.
func (r Report) ShouldFail() bool {
	for _, result := range r.Rules {
		if result.Status != StatusViolation {
			continue
		}
		for _, finding := range result.Findings {
			if finding.Suppression == nil {
				return true
			}
		}
	}
	return false
}

func nodeEvidence(node intelligence.Node) string {
	span := node.SourceSpan
	if span.File != "" && span.StartLine > 0 {
		return span.File + ":" + strconv.FormatUint(uint64(span.StartLine), 10) + " " + node.ID
	}
	return node.ID
}
