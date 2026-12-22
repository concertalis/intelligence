package intelligence_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/concertalis/contracts"
	"github.com/concertalis/intelligence"
)

func snapshotGraph() intelligence.Graph {
	return intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "package:example.com/app", Kind: intelligence.NodePackage, Name: "app"},
			{ID: "config-key:database.password", Kind: intelligence.NodeConfigKey, Name: "password=super-secret-value"},
			{ID: "service:app.UserService", Kind: intelligence.NodeService, Name: "UserService"},
		},
		Edges: []intelligence.Edge{
			{
				From: "service:app.UserService", Kind: intelligence.EdgeReferences,
				To: "package:example.com/app", Confidence: intelligence.VerifiedStatic,
				Evidence: "internal/app/service.go:10 uses package",
			},
			{
				From: "service:app.UserService", Kind: intelligence.EdgeReferences,
				To: "config-key:database.password", Confidence: intelligence.Declared,
				Evidence: "internal/app/service.go:12 loads password=super-secret-value and token=abc123",
			},
		},
	}
}

func snapshotMetadata() intelligence.SnapshotMetadata {
	return intelligence.SnapshotMetadata{
		SchemaVersion: intelligence.SchemaVersion(),
		GOOS:          "linux",
		GOARCH:        "amd64",
		BuildTags:     []string{"integration", "debug", "integration"},
	}
}

func TestBuildSnapshotContract(t *testing.T) {
	t.Parallel()

	snapshot, err := intelligence.BuildSnapshot(snapshotGraph(), snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if powers := snapshot.Graph.Validate(); powers != nil {
		t.Fatalf("snapshot graph does not validate: %v", powers)
	}
	if !strings.HasPrefix(snapshot.Hash, "sha256:") {
		t.Errorf("hash = %q, want sha256 prefix", snapshot.Hash)
	}
	if len(snapshot.Hash) != len("sha256:")+64 {
		t.Errorf("hash = %q, want 64 hex digits", snapshot.Hash)
	}
	if snapshot.Metadata.GOOS != "linux" || snapshot.Metadata.GOARCH != "amd64" {
		t.Errorf("target = %s/%s, want linux/amd64", snapshot.Metadata.GOOS, snapshot.Metadata.GOARCH)
	}
	if len(snapshot.Metadata.BuildTags) != 2 ||
		snapshot.Metadata.BuildTags[0] != "debug" || snapshot.Metadata.BuildTags[1] != "integration" {
		t.Errorf("build tags = %v, want sorted unique [debug integration]", snapshot.Metadata.BuildTags)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	for _, secret := range []string{"super-secret-value", "abc123"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("snapshot JSON leaks %q:\n%s", secret, data)
		}
	}
	if !bytes.Contains(data, []byte(intelligence.RedactionMarker)) {
		t.Errorf("snapshot JSON has no redaction marker:\n%s", data)
	}

	want := marshalIndent(t, snapshot)
	path := filepath.Join("testdata", "snapshot.golden.json")
	if *update {
		if writeErr := os.WriteFile(path, want, 0o644); writeErr != nil {
			t.Fatalf("write golden: %v", writeErr)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(want, got) {
		t.Fatalf("snapshot does not match %s\n--- got ---\n%s\n--- want ---\n%s", path, want, got)
	}
}

func TestBuildSnapshotDeterministic(t *testing.T) {
	t.Parallel()

	first, err := intelligence.BuildSnapshot(snapshotGraph(), snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot first: %v", err)
	}
	second, err := intelligence.BuildSnapshot(snapshotGraph(), snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot second: %v", err)
	}
	if first.Hash != second.Hash {
		t.Errorf("hash not deterministic: %s != %s", first.Hash, second.Hash)
	}
	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	secondJSON, err := json.Marshal(second)
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Errorf("snapshot JSON is not byte-stable:\n%s\n---\n%s", firstJSON, secondJSON)
	}

	shuffledGraph := snapshotGraph()
	shuffledGraph.Nodes[0], shuffledGraph.Nodes[2] = shuffledGraph.Nodes[2], shuffledGraph.Nodes[0]
	shuffledGraph.Edges[0], shuffledGraph.Edges[1] = shuffledGraph.Edges[1], shuffledGraph.Edges[0]
	shuffledMeta := snapshotMetadata()
	shuffledMeta.BuildTags = []string{"integration", "debug"}
	third, err := intelligence.BuildSnapshot(shuffledGraph, shuffledMeta)
	if err != nil {
		t.Fatalf("BuildSnapshot shuffled: %v", err)
	}
	if third.Hash != first.Hash {
		t.Errorf("canonical ordering changed hash: %s != %s", third.Hash, first.Hash)
	}

	otherTarget := snapshotMetadata()
	otherTarget.GOOS = "darwin"
	fourth, err := intelligence.BuildSnapshot(snapshotGraph(), otherTarget)
	if err != nil {
		t.Fatalf("BuildSnapshot other target: %v", err)
	}
	if fourth.Hash == first.Hash {
		t.Error("changing the target did not change the hash")
	}
}

func TestBuildSnapshotDoesNotModifyInput(t *testing.T) {
	t.Parallel()

	graph := snapshotGraph()
	original := append([]intelligence.Node(nil), graph.Nodes...)
	if _, err := intelligence.BuildSnapshot(graph, snapshotMetadata()); err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	for i, node := range graph.Nodes {
		if node != original[i] {
			t.Errorf("node %d changed from %+v to %+v", i, original[i], node)
		}
	}
	if graph.Nodes[1].Name != "password=super-secret-value" {
		t.Errorf("input node was redacted in place: %q", graph.Nodes[1].Name)
	}
}

func TestBuildSnapshotRejectsInvalidGraph(t *testing.T) {
	t.Parallel()

	invalid := intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "service:app.Service", Kind: intelligence.NodeService, Name: "Service"}},
		Edges: []intelligence.Edge{{
			From: "service:app.Service", Kind: intelligence.EdgeReferences,
			To: "service:missing", Confidence: intelligence.Declared, Evidence: "somewhere:1",
		}},
	}
	snapshot, err := intelligence.BuildSnapshot(invalid, snapshotMetadata())
	if err == nil {
		t.Fatal("BuildSnapshot invalid graph: got nil, want an error")
	}
	if snapshot.Hash != "" || len(snapshot.Graph.Nodes) != 0 {
		t.Errorf("BuildSnapshot returned a partial snapshot: %+v", snapshot)
	}
	if _, ok := errors.AsType[intelligence.Problems](err); !ok {
		t.Errorf("error does not unwrap to Problems: %v", err)
	}
}

func TestBuildSnapshotKeepsRouteIDsDistinct(t *testing.T) {
	t.Parallel()

	graph := intelligence.Graph{
		Nodes: []intelligence.Node{
			{ID: "route:/token:refresh", Kind: intelligence.NodeRoute, Name: "POST /token:refresh"},
			{ID: "route:/token:revoke", Kind: intelligence.NodeRoute, Name: "POST /token:revoke"},
			{ID: "service:app.TokenService", Kind: intelligence.NodeService, Name: "TokenService"},
		},
		Edges: []intelligence.Edge{
			{
				From: "route:/token:refresh", Kind: intelligence.EdgeHandles,
				To: "service:app.TokenService", Confidence: intelligence.VerifiedStatic,
				Evidence: "internal/token/routes.go:10",
			},
			{
				From: "route:/token:revoke", Kind: intelligence.EdgeHandles,
				To: "service:app.TokenService", Confidence: intelligence.VerifiedStatic,
				Evidence: "internal/token/routes.go:20",
			},
		},
	}
	snapshot, err := intelligence.BuildSnapshot(graph, snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if problems := snapshot.Graph.Validate(); problems != nil {
		t.Fatalf("snapshot graph does not validate: %v", problems)
	}
	seen := make(map[string]bool, len(snapshot.Graph.Nodes))
	for _, node := range snapshot.Graph.Nodes {
		seen[node.ID] = true
	}
	for _, want := range []string{"route:/token:refresh", "route:/token:revoke"} {
		if !seen[want] {
			t.Errorf("snapshot lost route ID %q; nodes = %+v", want, snapshot.Graph.Nodes)
		}
	}
	if len(snapshot.Graph.Nodes) != 3 {
		t.Errorf("snapshot node count = %d, want 3 distinct nodes", len(snapshot.Graph.Nodes))
	}
}

// TestBuildSnapshotKeepsAuthoredNames checks that noun:verb permission and route
// names stay distinct, while real assignments in them are still redacted.
func TestBuildSnapshotKeepsAuthoredNames(t *testing.T) {
	t.Parallel()

	graph := intelligence.Graph{}
	keep := []string{"password:reset", "password:change", "token:read", "token:write", "api_key:read", "users.read"}
	for _, name := range keep {
		graph.Nodes = append(graph.Nodes,
			intelligence.Node{ID: "permission:" + name, Kind: intelligence.NodePermission, Name: name},
			intelligence.Node{ID: "route:" + name, Kind: intelligence.NodeRoute, Name: name},
		)
		graph.Edges = append(graph.Edges, intelligence.Edge{
			From: "route:" + name, Kind: intelligence.EdgeAuthorizes, To: "permission:" + name,
			Confidence: intelligence.Declared, Evidence: "routes.go:1",
		})
	}
	secrets := []string{"password=hunter2", "password: hunter2", `"password":"hunter2"`, "ghp_0123456789abcdefghij0123456789"}
	for _, secret := range secrets {
		graph.Nodes = append(graph.Nodes, intelligence.Node{ID: "permission:" + secret, Kind: intelligence.NodePermission, Name: secret})
	}
	// The same text outside a route or permission is still an assignment.
	graph.Nodes = append(graph.Nodes, intelligence.Node{ID: "service:app", Kind: intelligence.NodeService, Name: "token:hunter2"})

	snapshot, err := intelligence.BuildSnapshot(graph, snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	names := make(map[string]string, len(snapshot.Graph.Nodes))
	for _, node := range snapshot.Graph.Nodes {
		names[node.ID] = node.Name
	}
	for _, name := range keep {
		for _, prefix := range []string{"permission:", "route:"} {
			if got := names[prefix+name]; got != name {
				t.Errorf("node %s name = %q, want %q", prefix+name, got, name)
			}
		}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, secret := range []string{"hunter2", "ghp_"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("snapshot leaks %q:\n%s", secret, data)
		}
	}
}

func TestBuildSnapshotKeepsPathRouteNodes(t *testing.T) {
	t.Parallel()

	ids := []string{
		"route:POST /token:refresh",
		"route:POST /token:revoke",
		"route:POST /access_token:refresh",
		"route:POST /my-token:refresh",
		"route:POST /my-token:revoke",
		"route:POST /refresh-token:rotate",
		"route:POST /v1/user-api-key:rotate",
		"route:POST /v1.token:refresh",
	}
	graph := intelligence.Graph{}
	for _, id := range ids {
		graph.Nodes = append(graph.Nodes, intelligence.Node{ID: id, Kind: intelligence.NodeRoute, Name: id})
	}
	snapshot, err := intelligence.BuildSnapshot(graph, snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if problems := snapshot.Graph.Validate(); problems != nil {
		t.Fatalf("snapshot graph does not validate: %v", problems)
	}
	if len(snapshot.Graph.Nodes) != len(ids) {
		t.Fatalf("snapshot node count = %d, want %d distinct routes", len(snapshot.Graph.Nodes), len(ids))
	}
	seen := make(map[string]bool, len(snapshot.Graph.Nodes))
	for _, node := range snapshot.Graph.Nodes {
		seen[node.ID] = true
	}
	for _, id := range ids {
		if !seen[id] {
			t.Errorf("snapshot changed or lost route ID %q; nodes = %+v", id, snapshot.Graph.Nodes)
		}
	}
}

func TestRedactionIdempotent(t *testing.T) {
	t.Parallel()

	cases := []string{
		"password=hunter2",
		"token: abc123",
		`"api_key": "super-api-key"`,
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload",
		"postgres://user:secret-pass@db.internal:5432/app",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIEow\n-----END RSA PRIVATE KEY-----",
		"AKIAIOSFODNN7EXAMPLE",
		"route:/token:refresh",
		"secrets/password=hunter2",
		"db_password=hunter2",
		"DB_PASSWORD=hunter2",
		"db_password: hunter2",
		"https://h/x?token=hunter2",
		"route:POST /access_token:refresh",
		"route:POST /my-token:refresh",
		"route:POST /my-token:revoke",
		"route:POST /refresh-token:rotate",
		"route:POST /v1/user-api-key:rotate",
		"route:POST /v1.token:refresh",
		"/token:refresh",
		"/access_token:refresh",
		"/{token}:refresh",
		"_password=hunter2",
		"__token=hunter2",
		"dbPassword=hunter2",
		"accessToken=hunter2",
		"dbPassword: hunter2",
		"secrets/password: hunter2",
		"a/db-password: hunter2",
		"a/db-password=hunter2",
		"db.password=hunter2",
		"token:abc123",
		"token: " + intelligence.RedactionMarker,
		`password="` + intelligence.RedactionMarker + `"`,
		`"secrets/password":"hunter2"`,
		`{"dbPassword":"hunter2"}`,
		`'token': 'hunter2'`,
		`"password" = "hunter2"`,
		"DBPassword=hunter2",
		"AWSSecret: hunter2",
		"AWSAPIKey=hunter2",
		"db2Password=hunter2",
		`{"/token":"POST"}`,
		`{"/my-token":"POST"}`,
		"field:pkg.DBPassword:json",
		"OAuth=x",
		"OAuth: enabled",
		"COMPASSWORD=x",
		"/my-token:refresh",
		"/v1.token:refresh",
		"/{token}:refresh",
		"`password`: hunter2",
		"`password`=`hunter2`",
		`"db password":"hunter2"`,
		`"Secret Key":"hunter2"`,
		`"it's password": "hunter2"`,
		`"password":"hun\"ter2"`,
		`password="hun\"ter2"`,
		`{\"password\":\"hunter2\"}`,
		`{\"dbPassword\": \"hunter2\"}`,
		`{\\\"password\\\":\\\"hunter2\\\"}`,
		`{\\"password\\":\\"hunter2\\"}`,
		`{\"/token\":\"POST\"}`,
		"`/token`: POST",
		`"token count":"5"`,
		`"tokenizer x":"y"`,
		"secret_key=hunter2",
		`"secret-key": "hunter2"`,
		"secretKey=hunter2",
		`"api key":"hunter2"`,
		`"access key":"hunter2"`,
		`"private key":"hunter2"`,
		`"password":"hunter2`,
		`{\"password\":\"hunter2`,
	}
	for _, input := range cases {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			first, err := intelligence.BuildSnapshot(evidenceGraph(input), snapshotMetadata())
			if err != nil {
				t.Fatalf("BuildSnapshot first: %v", err)
			}
			firstEvidence := first.Graph.Edges[0].Evidence
			second, err := intelligence.BuildSnapshot(evidenceGraph(firstEvidence), snapshotMetadata())
			if err != nil {
				t.Fatalf("BuildSnapshot second: %v", err)
			}
			secondEvidence := second.Graph.Edges[0].Evidence
			if secondEvidence != firstEvidence {
				t.Errorf("redaction is not idempotent: first %q, second %q", firstEvidence, secondEvidence)
			}
			if second.Hash != first.Hash {
				t.Errorf("redaction changed the hash on a second pass: %s != %s", first.Hash, second.Hash)
			}
		})
	}
}

func TestBuildSnapshotIsIdempotent(t *testing.T) {
	t.Parallel()

	first, err := intelligence.BuildSnapshot(snapshotGraph(), snapshotMetadata())
	if err != nil {
		t.Fatalf("BuildSnapshot first: %v", err)
	}
	second, err := intelligence.BuildSnapshot(first.Graph, first.Metadata)
	if err != nil {
		t.Fatalf("BuildSnapshot second: %v", err)
	}
	if second.Hash != first.Hash {
		t.Errorf("snapshot hash changed on re-redaction: %s != %s", second.Hash, first.Hash)
	}
	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal first: %v", err)
	}
	secondJSON, err := json.Marshal(second)
	if err != nil {
		t.Fatalf("marshal second: %v", err)
	}
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Errorf("snapshot changed on re-redaction:\n%s\n---\n%s", firstJSON, secondJSON)
	}
}

func TestRedactSecrets(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		input  string
		secret string
		want   string
	}{
		{"password assignment", "password=hunter2", "hunter2", "password=" + intelligence.RedactionMarker},
		{"token assignment", "token: abc123", "abc123", "token: " + intelligence.RedactionMarker},
		{"query assignment", "https://h/x?token=hunter2", "hunter2", "https://h/x?token=" + intelligence.RedactionMarker},
		{"path assignment", "secrets/password=hunter2", "hunter2", "secrets/password=" + intelligence.RedactionMarker},
		{"prefixed underscore assignment", "db_password=hunter2", "hunter2", "db_password=" + intelligence.RedactionMarker},
		{"upper prefixed assignment", "DB_PASSWORD=hunter2", "hunter2", "DB_PASSWORD=" + intelligence.RedactionMarker},
		{"prefixed colon assignment", "db_password: hunter2", "hunter2", "db_password: " + intelligence.RedactionMarker},
		{"token route refresh", "route:POST /token:refresh", "token:refresh", "route:POST /token:refresh"},
		{"token route revoke", "route:POST /token:revoke", "token:revoke", "route:POST /token:revoke"},
		{"access token route", "route:POST /access_token:refresh", "access_token:refresh", "route:POST /access_token:refresh"},
		{"hyphenated token route refresh", "route:POST /my-token:refresh", "my-token:refresh", "route:POST /my-token:refresh"},
		{"hyphenated token route revoke", "route:POST /my-token:revoke", "my-token:revoke", "route:POST /my-token:revoke"},
		{"hyphenated refresh token route", "route:POST /refresh-token:rotate", "refresh-token:rotate", "route:POST /refresh-token:rotate"},
		{"nested hyphenated api key route", "route:POST /v1/user-api-key:rotate", "user-api-key:rotate", "route:POST /v1/user-api-key:rotate"},
		{"dotted token route", "route:POST /v1.token:refresh", "v1.token:refresh", "route:POST /v1.token:refresh"},
		{"token path", "/token:refresh", "token:refresh", "/token:refresh"},
		{"access token path", "/access_token:refresh", "access_token:refresh", "/access_token:refresh"},
		{"braced token path", "/{token}:refresh", "token}:refresh", "/{token}:refresh"},
		{"leading underscore password", "_password=hunter2", "hunter2", "_password=" + intelligence.RedactionMarker},
		{"leading double underscore token", "__token=hunter2", "hunter2", "__token=" + intelligence.RedactionMarker},
		{"camel case password", "dbPassword=hunter2", "hunter2", "dbPassword=" + intelligence.RedactionMarker},
		{"camel case token", "accessToken=hunter2", "hunter2", "accessToken=" + intelligence.RedactionMarker},
		{"camel case colon", "dbPassword: hunter2", "hunter2", "dbPassword: " + intelligence.RedactionMarker},
		{"slash colon with space", "secrets/password: hunter2", "hunter2", "secrets/password: " + intelligence.RedactionMarker},
		{"hyphenated slash colon with space", "a/db-password: hunter2", "hunter2", "a/db-password: " + intelligence.RedactionMarker},
		{"hyphenated slash equals", "a/db-password=hunter2", "hunter2", "a/db-password=" + intelligence.RedactionMarker},
		{"dotted key equals", "db.password=hunter2", "hunter2", "db.password=" + intelligence.RedactionMarker},
		{"token colon no space", "token:abc123", "abc123", "token:" + intelligence.RedactionMarker},
		{"not an assignment compressed password", "compassword=x", "compassword=x", "compassword=x"},
		{"not an assignment tokenizer", "tokenizer=x", "tokenizer=x", "tokenizer=x"},
		{"api key json", `"api_key": "super-api-key"`, "super-api-key", intelligence.RedactionMarker},
		{"bearer header", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload", "eyJhbGciOiJIUzI1NiJ9.payload", intelligence.RedactionMarker},
		{"uri credentials", "postgres://user:secret-pass@db.internal:5432/app", "secret-pass", "postgres://" + intelligence.RedactionMarker + "@db.internal:5432/app"},
		{"private key", "-----BEGIN RSA PRIVATE KEY-----\nMIIEow\n-----END RSA PRIVATE KEY-----", "MIIEow", intelligence.RedactionMarker},
		{"aws key", "AKIAIOSFODNN7EXAMPLE", "AKIAIOSFODNN7EXAMPLE", intelligence.RedactionMarker},
		{"github token", "ghp_0123456789abcdefghij0123456789", "ghp_0123456789abcdefghij0123456789", intelligence.RedactionMarker},
		{"api token", "sk-0123456789abcdefghij", "sk-0123456789abcdefghij", intelligence.RedactionMarker},
		{"ordinary evidence", "internal/app/service.go:12 uses package", "internal/app/service.go:12 uses package", "internal/app/service.go:12 uses package"},
		{"quoted slash key", `"secrets/password":"hunter2"`, "hunter2", `"secrets/password":` + intelligence.RedactionMarker},
		{"quoted camel case key", `{"dbPassword":"hunter2"}`, "hunter2", `{"dbPassword":` + intelligence.RedactionMarker + `}`},
		{"single quoted key", `'token': 'hunter2'`, "hunter2", `'token': ` + intelligence.RedactionMarker},
		{"quoted key before equals", `"password" = "hunter2"`, "hunter2", `"password" = ` + intelligence.RedactionMarker},
		{"upper prefixed camel case password", "DBPassword=hunter2", "hunter2", "DBPassword=" + intelligence.RedactionMarker},
		{"upper prefixed camel case colon", "AWSSecret: hunter2", "hunter2", "AWSSecret: " + intelligence.RedactionMarker},
		{"upper prefixed api key suffix", "AWSAPIKey=hunter2", "hunter2", "AWSAPIKey=" + intelligence.RedactionMarker},
		{"digit prefixed camel case password", "db2Password=hunter2", "hunter2", "db2Password=" + intelligence.RedactionMarker},
		{"quoted slash map key", `{"/token":"POST"}`, `{"/token":"POST"}`, `{"/token":"POST"}`},
		{"quoted hyphenated slash map key", `{"/my-token":"POST"}`, `{"/my-token":"POST"}`, `{"/my-token":"POST"}`},
		{"not an assignment dotted camel case colon", "field:pkg.DBPassword:json", "field:pkg.DBPassword:json", "field:pkg.DBPassword:json"},
		{"not an assignment OAuth equals", "OAuth=x", "OAuth=x", "OAuth=x"},
		{"not an assignment OAuth colon", "OAuth: enabled", "OAuth: enabled", "OAuth: enabled"},
		{"not an assignment upper compressed password", "COMPASSWORD=x", "COMPASSWORD=x", "COMPASSWORD=x"},
		{"hyphenated token path refresh", "/my-token:refresh", "/my-token:refresh", "/my-token:refresh"},
		{"dotted token path refresh", "/v1.token:refresh", "/v1.token:refresh", "/v1.token:refresh"},
		{"braced token path refresh", "/{token}:refresh", "/{token}:refresh", "/{token}:refresh"},
		{"escaped json password", `{\"password\":\"hunter2\"}`, "hunter2", `{\"password\":` + intelligence.RedactionMarker + `}`},
		{"escaped json camel case password", `{\"dbPassword\": \"hunter2\"}`, "hunter2", `{\"dbPassword\": ` + intelligence.RedactionMarker + `}`},
		{"double escaped json password", `{\\\"password\\\":\\\"hunter2\\\"}`, "hunter2", `{\\\"password\\\":` + intelligence.RedactionMarker + `}`},
		{"backtick quoted key with colon", "`password`: hunter2", "hunter2", "`password`: " + intelligence.RedactionMarker},
		{"backtick quoted key and value", "`password`=`hunter2`", "hunter2", "`password`=" + intelligence.RedactionMarker},
		{"spaced key word", `"db password":"hunter2"`, "hunter2", `"db password":` + intelligence.RedactionMarker},
		{"spaced compound secret key", `"Secret Key":"hunter2"`, "hunter2", `"Secret Key":` + intelligence.RedactionMarker},
		{"quoted key with apostrophe", `"it's password": "hunter2"`, "hunter2", `"it's password": ` + intelligence.RedactionMarker},
		{"escaped quote inside quoted value", `"password":"hun\"ter2"`, "ter2", `"password":` + intelligence.RedactionMarker},
		{"escaped quote inside unquoted key value", `password="hun\"ter2"`, "ter2", `password=` + intelligence.RedactionMarker},
		{"value ending in a backslash", `{"password":"hunter2\\","user":"bob"}`, "hunter2", `{"password":` + intelligence.RedactionMarker + `,"user":"bob"}`},
		{"escaped value ending in a backslash", `{\"password\":\"hunter2\\\\\",\"user\":\"bob\"}`, "hunter2", `{\"password\":` + intelligence.RedactionMarker + `,\"user\":\"bob\"}`},
		{"escaped value with an escaped quote", `{\"password\":\"hun\\\"ter2\",\"user\":\"bob\"}`, "ter2", `{\"password\":` + intelligence.RedactionMarker + `,\"user\":\"bob\"}`},
		{"unterminated quoted value", `"password":"hunter2`, "hunter2", `"password":` + intelligence.RedactionMarker},
		{"secret underscore key", "secret_key=hunter2", "hunter2", "secret_key=" + intelligence.RedactionMarker},
		{"secret hyphen key", `"secret-key": "hunter2"`, "hunter2", `"secret-key": ` + intelligence.RedactionMarker},
		{"secret camel key", "secretKey=hunter2", "hunter2", "secretKey=" + intelligence.RedactionMarker},
		{"spaced api key", `"api key":"hunter2"`, "hunter2", `"api key":` + intelligence.RedactionMarker},
		{"spaced access key", `"access key":"hunter2"`, "hunter2", `"access key":` + intelligence.RedactionMarker},
		{"spaced private key", `"private key":"hunter2"`, "hunter2", `"private key":` + intelligence.RedactionMarker},
		{"not an assignment escaped slash map key", `{\"/token\":\"POST\"}`, `{\"/token\":\"POST\"}`, `{\"/token\":\"POST\"}`},
		{"not an assignment backtick slash map key", "`/token`: POST", "`/token`: POST", "`/token`: POST"},
		{"not an assignment token count", `"token count":"5"`, `"token count":"5"`, `"token count":"5"`},
		{"not an assignment tokenizer space", `"tokenizer x":"y"`, `"tokenizer x":"y"`, `"tokenizer x":"y"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			snapshot, err := intelligence.BuildSnapshot(evidenceGraph(tc.input), snapshotMetadata())
			if err != nil {
				t.Fatalf("BuildSnapshot: %v", err)
			}
			data, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if tc.want != tc.input && bytes.Contains(data, []byte(tc.secret)) {
				t.Errorf("snapshot leaks %q:\n%s", tc.secret, data)
			}
			evidence := snapshot.Graph.Edges[0].Evidence
			if !strings.Contains(evidence, tc.want) {
				t.Errorf("snapshot evidence %q does not contain %q:\n%s", evidence, tc.want, data)
			}
		})
	}
}

func TestRedactionIdempotentGenerated(t *testing.T) {
	t.Parallel()

	keys := []string{
		"password", "token", "secret", "api_key", "dbPassword", "DBPassword",
		"AWSSecret", "AWSAPIKey", "db2Password", "OAuth", "compassword",
		"tokenizer", "/token", "my-token", "v1.token", "{token}", "secrets/password",
		"db password", "Secret Key", "it's password", "secret_key", "secret-key",
		"secretKey",
	}
	prefixes := []string{"", "secrets/", "route:POST /", "field:pkg."}
	quotes := []string{"", `"`, "'", "`", `\"`, `\\\"`}
	separators := []string{"=", ":", ": ", " = "}
	values := []string{
		"hunter2",
		`"hunter2"`,
		"'hunter2'",
		"`hunter2`",
		`\"hunter2\"`,
		`"hun\"ter2"`,
		intelligence.RedactionMarker,
		`"` + intelligence.RedactionMarker + `"`,
	}
	for _, key := range keys {
		for _, prefix := range prefixes {
			for _, quote := range quotes {
				for _, sep := range separators {
					for _, value := range values {
						input := quote + prefix + key + quote + sep + value
						first, err := intelligence.BuildSnapshot(evidenceGraph(input), snapshotMetadata())
						if err != nil {
							t.Fatalf("BuildSnapshot first for %q: %v", input, err)
						}
						firstEvidence := first.Graph.Edges[0].Evidence
						second, err := intelligence.BuildSnapshot(evidenceGraph(firstEvidence), snapshotMetadata())
						if err != nil {
							t.Fatalf("BuildSnapshot second for %q: %v", input, err)
						}
						secondEvidence := second.Graph.Edges[0].Evidence
						if secondEvidence != firstEvidence {
							t.Errorf("redaction is not idempotent for %q: first %q, second %q", input, firstEvidence, secondEvidence)
						}
						if second.Hash != first.Hash {
							t.Errorf("redaction changed the hash for %q: %s != %s", input, first.Hash, second.Hash)
						}
					}
				}
			}
		}
	}
}

func TestRedactionGeneratedSecrets(t *testing.T) {
	t.Parallel()

	const secret = "hunter2"
	keywords := []string{
		"authorization", "credentials", "credential", "sessionsecret",
		"session_secret", "session-secret", "privatekey", "private_key",
		"private-key", "accesskey", "access_key", "access-key", "apikey",
		"api_key", "api-key", "secretkey", "secret_key", "secret-key",
		"password", "passwd", "secret", "token", "cookie", "auth", "pwd",
		"secret key", "api key", "access key", "private key",
	}
	quotes := []string{"", `"`, "'", "`"}
	depths := []int{0, 1, 2, 3}
	separators := []string{"=", ":", ": ", " = "}
	fragments := make([]string, 0, len(secret)-2)
	for i := 0; i+3 <= len(secret); i++ {
		fragments = append(fragments, secret[i:i+3])
	}
	assertRedacted := func(input string) {
		t.Helper()
		snapshot, err := intelligence.BuildSnapshot(evidenceGraph(input), snapshotMetadata())
		if err != nil {
			t.Fatalf("BuildSnapshot for %q: %v", input, err)
		}
		evidence := snapshot.Graph.Edges[0].Evidence
		if !strings.Contains(evidence, intelligence.RedactionMarker) {
			t.Errorf("input %q was not redacted: evidence %q", input, evidence)
		}
		for _, fragment := range fragments {
			if strings.Contains(evidence, fragment) {
				t.Errorf("input %q leaks secret fragment %q in evidence %q", input, fragment, evidence)
			}
		}
	}
	for _, keyword := range keywords {
		for _, quote := range quotes {
			for _, depth := range depths {
				if quote == "" && (depth > 0 || strings.Contains(keyword, " ")) {
					continue
				}
				keyDelimiter := strings.Repeat(`\`, depth) + quote
				for _, sep := range separators {
					assertRedacted(keyDelimiter + keyword + keyDelimiter + sep + secret)
					if quote != "" {
						assertRedacted(keyDelimiter + keyword + keyDelimiter + sep + keyDelimiter + secret + keyDelimiter)
					}
				}
			}
		}
	}
}

func evidenceGraph(evidence string) intelligence.Graph {
	return intelligence.Graph{
		Nodes: []intelligence.Node{{ID: "package:app", Kind: intelligence.NodePackage, Name: "app"}},
		Edges: []intelligence.Edge{{
			From: "package:app", Kind: intelligence.EdgeReferences,
			To: "package:app", Confidence: intelligence.Declared, Evidence: evidence,
		}},
	}
}

func TestSnapshotDefaultsTarget(t *testing.T) {
	t.Parallel()

	snapshot, err := intelligence.BuildSnapshot(snapshotGraph(), intelligence.SnapshotMetadata{})
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if snapshot.Metadata.SchemaVersion != intelligence.SchemaVersion() {
		t.Errorf("schema version = %v, want %v", snapshot.Metadata.SchemaVersion, intelligence.SchemaVersion())
	}
	if snapshot.Metadata.GOOS == "" || snapshot.Metadata.GOARCH == "" {
		t.Errorf("target defaults are empty: %s/%s", snapshot.Metadata.GOOS, snapshot.Metadata.GOARCH)
	}
	if snapshot.Metadata.BuildTags == nil {
		t.Error("build tags are nil, want an empty list")
	}
	if snapshot.Metadata.SchemaVersion == (contracts.SchemaVersion{}) {
		t.Error("schema version defaulted to zero")
	}
}
