package intelligence

import (
	"regexp"
	"strings"

	"github.com/concertalis/contracts"
)

// RedactionMarker replaces a value removed from a snapshot.
const RedactionMarker = "[REDACTED]"

// assignmentValuePattern matches a value, including an already redacted one so
// redaction stays idempotent.
const assignmentValuePattern = `("\[REDACTED\]"|'\[REDACTED\]'|\[REDACTED\]|"[^"]*"|'[^']*'|[^\s,;&"'\]]*)`

// assignmentValueAt anchors assignmentValuePattern at the start of a value.
var assignmentValueAt = regexp.MustCompile(`^` + assignmentValuePattern)

// assignmentKeyWords are the secret-like suffixes a key may end with. Compound
// names are listed so api_key, private-key and apikey match as a whole rather
// than relying on a bare "key".
var assignmentKeyWords = []string{
	"authorization",
	"credentials",
	"credential",
	"sessionsecret",
	"session_secret",
	"session-secret",
	"privatekey",
	"private_key",
	"private-key",
	"accesskey",
	"access_key",
	"access-key",
	"apikey",
	"api_key",
	"api-key",
	"password",
	"passwd",
	"secret",
	"token",
	"cookie",
	"auth",
	"pwd",
}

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

// redactSecretAssignments redacts secret-like assignments in s. An equals sign
// after a secret-like key is always an assignment. A quoted key, closed by a
// double or single quote before ":" or "=", is an assignment with or without
// whitespace, including camelCase keys, unless its text starts with "/" (a
// route used as a map key). An unquoted colon is an assignment when followed
// by whitespace, or when it is outside a path segment; a colon with no
// whitespace inside a path segment, such as /token:refresh or
// /my-token:refresh, is a route action and stays intact. A camelCase key such
// as dbPassword only counts at a lower-to-upper boundary, or after a capital
// letter or digit when the keyword is not all capitals, and only before "=" or
// ":" plus whitespace, so node IDs containing Go type names are not changed.
func redactSecretAssignments(s string) string {
	var replacements []redactionSpan
	for i := 0; i < len(s); {
		ch := s[i]
		if ch != '=' && ch != ':' {
			i++
			continue
		}
		keyStart, keyEnd, quoted, ok := assignmentKeyBefore(s, i)
		if !ok {
			i++
			continue
		}
		key := s[keyStart:keyEnd]
		if quoted && strings.HasPrefix(key, "/") {
			i++
			continue
		}
		colonSpace := ch == ':' && i+1 < len(s) && isRedactionSpace(s[i+1])
		matched, camel := secretAssignmentKey(key, ch == '=' || quoted || colonSpace)
		if !matched {
			i++
			continue
		}
		if !quoted && ch == ':' && !colonSpace && (camel || inPathSegment(s, keyStart)) {
			i++
			continue
		}
		valueStart := i + 1
		for valueStart < len(s) && isRedactionSpace(s[valueStart]) {
			valueStart++
		}
		value := assignmentValueAt.FindString(s[valueStart:])
		valueEnd := valueStart + len(value)
		if isRedactedValue(value) {
			if valueEnd > i {
				i = valueEnd
			} else {
				i++
			}
			continue
		}
		replacements = append(replacements, redactionSpan{start: valueStart, end: valueEnd})
		if valueEnd > i {
			i = valueEnd
		} else {
			i++
		}
	}
	if len(replacements) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	last := 0
	for _, span := range replacements {
		b.WriteString(s[last:span.start])
		b.WriteString(RedactionMarker)
		last = span.end
	}
	b.WriteString(s[last:])
	return b.String()
}

type redactionSpan struct {
	start int
	end   int
}

// assignmentKeyBefore returns the key ending immediately before the separator
// at sep. Whitespace before the separator is skipped. A closing double or
// single quote before ":" or "=" makes the key quoted: the returned span is the
// text between that quote and the matching opening quote, so a slash inside a
// quoted key is kept whole. Without an opening quote the quoted span falls back
// to the unquoted key characters before the quote. It reports false when no key
// precedes the separator, as with the colon after a closing brace.
func assignmentKeyBefore(s string, sep int) (int, int, bool, bool) {
	end := sep
	for end > 0 && isRedactionSpace(s[end-1]) {
		end--
	}
	if end > 0 && (s[end-1] == '"' || s[end-1] == '\'') {
		quote := s[end-1]
		quoteEnd := end - 1
		if open := strings.LastIndexByte(s[:quoteEnd], quote); open >= 0 {
			if quoteEnd <= open+1 {
				return 0, 0, false, false
			}
			return open + 1, quoteEnd, true, true
		}
		end = quoteEnd
	}
	start := end
	for start > 0 && isAssignmentKeyChar(s[start-1]) {
		start--
	}
	if start == end {
		return 0, 0, false, false
	}
	return start, end, false, true
}

// secretAssignmentKey reports whether key is secret-like. A keyword at the
// start of the key or after an underscore, hyphen, dot or slash is accepted in
// any case. A keyword attached to a lower-case letter is a camelCase key when
// it starts with an upper-case letter. A keyword attached to a capital letter
// or digit also counts when it starts with a capital and contains a lower-case
// letter, so DBPassword, AWSSecret, AWSAPIKey and db2Password are recognised
// while COMPASSWORD is not; OAuth is excluded by name. camelAllowed says
// whether a camelCase key is accepted here: only before "=", a quoted key, or
// ":" plus whitespace.
func secretAssignmentKey(key string, camelAllowed bool) (bool, bool) {
	if strings.HasSuffix(key, "OAuth") {
		return false, false
	}
	for _, word := range assignmentKeyWords {
		if len(key) < len(word) || !strings.EqualFold(key[len(key)-len(word):], word) {
			continue
		}
		start := len(key) - len(word)
		if start == 0 {
			return true, false
		}
		prev := key[start-1]
		if prev == '_' || prev == '-' || prev == '.' || prev == '/' {
			return true, false
		}
		suffix := key[start:]
		if !isASCIIUpper(suffix[0]) {
			continue
		}
		if isASCIILower(prev) {
			return camelAllowed, true
		}
		if (isASCIIUpper(prev) || isASCIIDigit(prev)) && hasASCIILower(suffix) {
			return camelAllowed, true
		}
	}
	return false, false
}

// inPathSegment reports whether the key starting at keyStart sits inside a path
// segment: the text after the preceding slash up to the key contains none of
// the characters that end a path segment.
func inPathSegment(s string, keyStart int) bool {
	slash := strings.LastIndexByte(s[:keyStart], '/')
	if slash < 0 {
		return false
	}
	segment := s[slash+1 : keyStart]
	for i := 0; i < len(segment); i++ {
		switch segment[i] {
		case ' ', '\t', '\n', '\f', '\r', '"', '\'', '/', '?', '#', '&', '=', ',', ';', ':':
			return false
		}
	}
	return true
}

func isAssignmentKeyChar(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.'
}

func isRedactionSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func isASCIILower(c byte) bool {
	return c >= 'a' && c <= 'z'
}

func isASCIIUpper(c byte) bool {
	return c >= 'A' && c <= 'Z'
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func hasASCIILower(s string) bool {
	for i := 0; i < len(s); i++ {
		if isASCIILower(s[i]) {
			return true
		}
	}
	return false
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
