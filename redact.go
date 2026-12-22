package intelligence

import (
	"regexp"
	"strings"

	"github.com/concertalis/contracts"
)

// RedactionMarker replaces a value removed from a snapshot.
const RedactionMarker = "[REDACTED]"

// assignmentKeyWords are the secret-like suffixes a key may end with. Compound
// names are listed so api_key, private-key, apikey, secret_key, secret-key,
// secretKey and the spaced forms such as "secret key" match as a whole rather
// than relying on a bare "key".
var assignmentKeyWords = []string{
	"authorization",
	"credentials",
	"credential",
	"sessionsecret",
	"session_secret",
	"session-secret",
	"secretkey",
	"secret_key",
	"secret-key",
	"secret key",
	"privatekey",
	"private_key",
	"private-key",
	"private key",
	"accesskey",
	"access_key",
	"access-key",
	"access key",
	"apikey",
	"api_key",
	"api-key",
	"api key",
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
	return redactText(s, false)
}

// redactNodeText redacts an ID or name belonging to the node called id. Route
// and permission names are written by the developer and often read noun:verb, so
// password:reset and token:refresh are names there, not assignments. Every other
// pattern still applies to them.
func redactNodeText(id, s string) string {
	authored := strings.HasPrefix(id, "route:") || strings.HasPrefix(id, "permission:")
	return redactText(s, authored)
}

func redactText(s string, authoredName bool) string {
	if s == "" {
		return s
	}
	s = pemPrivateKey.ReplaceAllString(s, RedactionMarker)
	s = authScheme.ReplaceAllString(s, "${1} "+RedactionMarker)
	s = uriCredentials.ReplaceAllString(s, "${1}"+RedactionMarker+"@")
	s = redactSecretAssignments(s, authoredName)
	s = awsKey.ReplaceAllString(s, RedactionMarker)
	s = githubToken.ReplaceAllString(s, RedactionMarker)
	s = apiToken.ReplaceAllString(s, RedactionMarker)
	return s
}

// redactSecretAssignments redacts secret-like assignments in s. An equals sign
// after a secret-like key is always an assignment. A quoted key, closed by a
// double quote, single quote or backtick before ":" or "=", is an assignment
// with or without whitespace, including camelCase keys, unless its text starts
// with "/" (a route used as a map key). Quotes may be preceded by backslashes
// (for example escaped JSON); the closing quote matches the opening quote and
// its backslash count, and a space inside a quoted key is a word boundary. An
// unquoted colon is an assignment when followed by whitespace, or when it is
// outside a path segment; a colon with no whitespace inside a path segment,
// such as /token:refresh or /my-token:refresh, is a route action and stays
// intact. A camelCase key such as dbPassword only counts at a lower-to-upper
// boundary, or after a capital letter or digit when the keyword is not all
// capitals, and only before "=" or ":" plus whitespace, so node IDs containing
// Go type names are not changed. A quoted value ends at the first matching
// quote with the same backslash count, skipping escaped quotes inside it; with
// no closing quote it is redacted to the end of s. With authoredName set, an
// unquoted colon with no whitespace after it is never an assignment.
func redactSecretAssignments(s string, authoredName bool) string {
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
		if !quoted && ch == ':' && !colonSpace && (authoredName || camel || inPathSegment(s, keyStart)) {
			i++
			continue
		}
		valueStart := i + 1
		for valueStart < len(s) && isRedactionSpace(s[valueStart]) {
			valueStart++
		}
		valueEnd, redacted := assignmentValueEnd(s, valueStart)
		if redacted {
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
// at sep. Whitespace before the separator is skipped. A closing double quote,
// single quote or backtick before ":" or "=" makes the key quoted: the returned
// span is the text between that quote and the matching opening quote, which
// must be the same quote character preceded by the same number of backslashes,
// so a slash inside a quoted key is kept whole and escaped JSON quotes are
// recognised. Without a matching opening quote the span falls back to the
// unquoted key characters before the closing delimiter. It reports false when
// no key precedes the separator, as with the colon after a closing brace.
func assignmentKeyBefore(s string, sep int) (int, int, bool, bool) {
	end := sep
	for end > 0 && isRedactionSpace(s[end-1]) {
		end--
	}
	if end > 0 && isQuote(s[end-1]) {
		quote := s[end-1]
		tokenStart := end - 1
		backslashes := 0
		for tokenStart > 0 && s[tokenStart-1] == '\\' {
			tokenStart--
			backslashes++
		}
		openQuote := -1
		for p := tokenStart - 1; p >= 0; p-- {
			if s[p] != quote {
				continue
			}
			runStart := p
			for runStart > 0 && s[runStart-1] == '\\' {
				runStart--
			}
			if p-runStart == backslashes {
				openQuote = p
				break
			}
		}
		if openQuote >= 0 {
			if tokenStart <= openQuote+1 {
				return 0, 0, false, false
			}
			return openQuote + 1, tokenStart, true, true
		}
		end = tokenStart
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
// start of the key or after an underscore, hyphen, dot, slash or space is
// accepted in any case. A keyword attached to a lower-case letter is a
// camelCase key when it starts with an upper-case letter. A keyword attached to
// a capital letter or digit also counts when it starts with a capital and
// contains a lower-case letter, so DBPassword, AWSSecret, AWSAPIKey and
// db2Password are recognised while COMPASSWORD is not; OAuth is excluded by
// name. camelAllowed says whether a camelCase key is accepted here: only before
// "=", a quoted key, or ":" plus whitespace.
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
		if prev == '_' || prev == '-' || prev == '.' || prev == '/' || isRedactionSpace(prev) {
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

// assignmentValueEnd returns the end offset of the value beginning at start
// and whether it is already the redaction marker. A value may begin with
// backslashes before a quote; its closing quote matches that quote character
// and backslash count, so an escaped quote inside the value does not end it. A
// value that itself ends in backslashes, such as "a\\", still ends there. A
// quoted value with no closing quote is redacted to the end of s.
func assignmentValueEnd(s string, start int) (int, bool) {
	if start >= len(s) {
		return start, false
	}
	if strings.HasPrefix(s[start:], RedactionMarker) {
		return start + len(RedactionMarker), true
	}
	quoteAt := start
	for quoteAt < len(s) && s[quoteAt] == '\\' {
		quoteAt++
	}
	if quoteAt < len(s) && isQuote(s[quoteAt]) {
		quote := s[quoteAt]
		backslashes := quoteAt - start
		for p := quoteAt + 1; p < len(s); p++ {
			if s[p] != quote {
				continue
			}
			runStart := p
			for runStart > quoteAt+1 && s[runStart-1] == '\\' {
				runStart--
			}
			// Extra backslashes that form whole escaped backslashes belong to
			// the value, so the quote still closes it: "a\\" ends in a backslash.
			extra := p - runStart - backslashes
			if extra < 0 || extra%(2*(backslashes+1)) != 0 {
				continue
			}
			return p + 1, s[quoteAt+1:p-backslashes] == RedactionMarker
		}
		return len(s), false
	}
	p := start
	for p < len(s) && !isValueBoundary(s[p]) {
		p++
	}
	return p, false
}

func isQuote(c byte) bool {
	return c == '"' || c == '\'' || c == '`'
}

func isValueBoundary(c byte) bool {
	return isRedactionSpace(c) || c == ',' || c == ';' || c == '&' || c == '"' || c == '\'' || c == ']'
}

func redactGraph(g Graph) Graph {
	nodes := make([]Node, 0, len(g.Nodes))
	for _, node := range g.Nodes {
		span := node.SourceSpan
		span.File = redactString(span.File)
		nodes = append(nodes, Node{
			ID:            redactNodeText(node.ID, node.ID),
			Kind:          node.Kind,
			Name:          redactNodeText(node.ID, node.Name),
			SchemaVersion: node.SchemaVersion,
			SourceSpan:    span,
			ModuleVersion: redactString(node.ModuleVersion),
			Revision:      contracts.Revision(redactString(string(node.Revision))),
		})
	}
	edges := make([]Edge, 0, len(g.Edges))
	for _, edge := range g.Edges {
		edges = append(edges, Edge{
			From:       redactNodeText(edge.From, edge.From),
			Kind:       edge.Kind,
			To:         redactNodeText(edge.To, edge.To),
			Confidence: edge.Confidence,
			Evidence:   redactString(edge.Evidence),
		})
	}
	return Graph{Nodes: nodes, Edges: edges}
}
