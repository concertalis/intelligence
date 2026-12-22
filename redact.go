package intelligence

import (
	"regexp"

	"github.com/concertalis/contracts"
)

// RedactionMarker replaces a value removed from a snapshot.
const RedactionMarker = "[REDACTED]"

// assignmentKeyPattern matches a secret-like key, optionally prefixed by underscore- or
// hyphen-separated segments such as db_password, DB_PASSWORD or my-api-key.
const assignmentKeyPattern = `(?:[A-Za-z0-9]+[_-])*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|credentials|authorization|auth|cookie|session[_-]?secret)`

// assignmentValuePattern matches a value, including an already redacted one so redaction
// stays idempotent.
const assignmentValuePattern = `("\[REDACTED\]"|'\[REDACTED\]'|\[REDACTED\]|"[^"]*"|'[^']*'|[^\s,;&"'\]]*)`

// secretAssignEquals matches an equals assignment. An equals after a
// secret-like key is an assignment even when the key follows a slash, as in
// secrets/password=hunter2; the delimiter may not be a word character so
// db_password and DB_PASSWORD keep their full key.
var secretAssignEquals = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_])(` + assignmentKeyPattern + `)\b(\s*=\s*)` + assignmentValuePattern)

// secretAssignColon matches a colon assignment. The key must start at the
// beginning of the string or after a delimiter that is neither a word
// character nor a path separator, so route segments such as /token:refresh and
// /access_token:refresh are left alone, while db_password: hunter2 matches.
var secretAssignColon = regexp.MustCompile(`(?i)(^|[^/\w])(` + assignmentKeyPattern + `)\b("?\s*:\s*)` + assignmentValuePattern)

var (
	pemPrivateKey  = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
	uriCredentials = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s@]*:[^/\s@]*)@`)
	authScheme     = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
	awsKey         = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	githubToken    = regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`)
	apiToken       = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`)
)

// redactString removes secret-like values from s. It is deterministic and
// idempotent, so redacting an already redacted value changes nothing.
func redactString(s string) string {
	if s == "" {
		return s
	}
	s = pemPrivateKey.ReplaceAllString(s, RedactionMarker)
	s = authScheme.ReplaceAllString(s, "${1} "+RedactionMarker)
	s = uriCredentials.ReplaceAllString(s, "${1}"+RedactionMarker+"@")
	s = redactSecretAssignments(s)
	s = awsKey.ReplaceAllString(s, RedactionMarker)
	s = githubToken.ReplaceAllString(s, RedactionMarker)
	s = apiToken.ReplaceAllString(s, RedactionMarker)
	return s
}

func redactSecretAssignments(s string) string {
	s = redactWith(s, secretAssignEquals)
	return redactWith(s, secretAssignColon)
}

func redactWith(s string, re *regexp.Regexp) string {
	return re.ReplaceAllStringFunc(s, func(match string) string {
		groups := re.FindStringSubmatch(match)
		if len(groups) < 5 || isRedactedValue(groups[4]) {
			return match
		}
		return groups[1] + groups[2] + groups[3] + RedactionMarker
	})
}

func isRedactedValue(value string) bool {
	if value == RedactionMarker {
		return true
	}
	if len(value) < 2 {
		return false
	}
	if value[0] == '"' && value[len(value)-1] == '"' {
		return value[1:len(value)-1] == RedactionMarker
	}
	if value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1:len(value)-1] == RedactionMarker
	}
	return false
}

func redactGraph(g Graph) Graph {
	nodes := make([]Node, 0, len(g.Nodes))
	for _, node := range g.Nodes {
		span := node.SourceSpan
		span.File = redactString(span.File)
		nodes = append(nodes, Node{
			ID:            redactString(node.ID),
			Kind:          node.Kind,
			Name:          redactString(node.Name),
			SchemaVersion: node.SchemaVersion,
			SourceSpan:    span,
			ModuleVersion: redactString(node.ModuleVersion),
			Revision:      contracts.Revision(redactString(string(node.Revision))),
		})
	}
	edges := make([]Edge, 0, len(g.Edges))
	for _, edge := range g.Edges {
		edges = append(edges, Edge{
			From:       redactString(edge.From),
			Kind:       edge.Kind,
			To:         redactString(edge.To),
			Confidence: edge.Confidence,
			Evidence:   redactString(edge.Evidence),
		})
	}
	return Graph{Nodes: nodes, Edges: edges}
}
