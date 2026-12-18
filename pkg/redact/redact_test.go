package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestText_RedactsCredentials(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"url userinfo", "proxy_pass https://admin:s3cr3t@backend.example.com/api;", "proxy_pass https://<redacted>@backend.example.com/api;"},
		{"bearer header", "proxy_set_header Authorization 'Bearer abc123';", "proxy_set_header Authorization '<redacted>';"},
		{"authorization line", "Authorization: Bearer abc", "Authorization: Bearer <redacted>"},
		{"literal credential header", `proxy_set_header X-Api-Key "my-literal-key";`, `proxy_set_header X-Api-Key "<redacted>";`},
		{"jwt", "token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sig_nature-1", "token <redacted>"},
		{"set variable", `set $backend_password "hunter2";`, `set $backend_password "<redacted>";`},
		{"key value", "client_secret=abcdef&other=1", "client_secret=<redacted>&other=1"},
		{"yaml key", "password: hunter2", "password: <redacted>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, String(tt.in))
		})
	}
}

func TestText_KeepsNonSecrets(t *testing.T) {
	for _, in := range []string{
		"proxy_set_header Authorization $http_authorization;",
		"proxy_set_header Host $host;",
		"tokenpath: /var/run/secrets/ngf/serviceaccount/token",
		"key: /var/run/secrets/ngf/tls.key",
		"ssl_certificate_key /etc/nginx/secrets/tls.key;",
		"secretRef:\n  name: my-secret",
		"auth_basic_user_file /etc/nginx/secrets/htpasswd;",
		"server_tokens off;",
		"proxy_pass http://upstream.default.svc:8080;",
		`set $svc "backend";`,
	} {
		assert.Equal(t, in, String(in))
	}
}

func TestJSON_RedactsStringValuesAndKeepsStructure(t *testing.T) {
	in := []byte(`{"kind":"SnippetsFilter","count":3,"spec":{"snippets":[{"context":"http","value":"proxy_set_header Authorization 'Bearer abc123'; a < b & c"}]},"ok":true}`)

	out := JSON(in)

	var doc map[string]any
	assert.NoError(t, json.Unmarshal(out, &doc))
	assert.Equal(t, "SnippetsFilter", doc["kind"])
	assert.Equal(t, json.Number("3"), json.Number(string(mustMarshal(t, doc["count"]))))
	assert.Equal(t, true, doc["ok"])
	value := doc["spec"].(map[string]any)["snippets"].([]any)[0].(map[string]any)["value"].(string)
	assert.Equal(t, "proxy_set_header Authorization '<redacted>'; a < b & c", value)
	assert.NotContains(t, string(out), "abc123")
	assert.NotContains(t, string(out), `\u003c`, "HTML characters are not escaped")
}

func TestJSON_InvalidJSONFallsBackToText(t *testing.T) {
	assert.Equal(t, "password: <redacted>", string(JSON([]byte("password: hunter2"))))
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	assert.NoError(t, err)
	return b
}

func TestJSON_RedactsJSONEmbeddedInStrings(t *testing.T) {
	inner := `{"spec":{"snippets":[{"value":"set $backend_password \"hunter2\";\nproxy_pass https://u:pw@backend/;"}]}}`
	outer, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": map[string]any{
		"kubectl.kubernetes.io/last-applied-configuration": inner,
	}}})
	assert.NoError(t, err)

	out := JSON(outer)

	assert.NotContains(t, string(out), "hunter2")
	assert.NotContains(t, string(out), "u:pw")
	var doc map[string]any
	assert.NoError(t, json.Unmarshal(out, &doc))
	annotation := doc["metadata"].(map[string]any)["annotations"].(map[string]any)["kubectl.kubernetes.io/last-applied-configuration"].(string)
	var nested map[string]any
	assert.NoError(t, json.Unmarshal([]byte(annotation), &nested), "the embedded document stays valid JSON")
}

func TestJSON_RedactsSensitiveKeys(t *testing.T) {
	out := string(JSON([]byte(`{"password":"hunter2","apiKey":"live-123","count":5,"secretName":"keep","empty":{"token":""},"nested":{"client_secret":"abc"}}`)))
	for _, leaked := range []string{"hunter2", "live-123", `"abc"`} {
		if strings.Contains(out, leaked) {
			t.Errorf("%q leaked: %s", leaked, out)
		}
	}
	for _, kept := range []string{`"secretName": "keep"`, `"count": 5`, `"token": ""`} {
		if !strings.Contains(out, kept) {
			t.Errorf("expected %q to be kept: %s", kept, out)
		}
	}
}

func TestString_DoesNotTruncateStringsStartingWithJSON(t *testing.T) {
	for _, in := range []string{"[1] OOMKilled: password=hunter2", "{} extra details"} {
		out := String(in)
		if strings.Contains(out, "hunter2") {
			t.Errorf("secret leaked: %q", out)
		}
		if !strings.HasPrefix(out, in[:3]) || len(out) < 10 {
			t.Errorf("string truncated: %q -> %q", in, out)
		}
	}
	out := string(JSON([]byte(`{"message":"[1] OOMKilled: password=hunter2"}`)))
	if !strings.Contains(out, "[1] OOMKilled") || strings.Contains(out, "hunter2") {
		t.Errorf("unexpected output: %s", out)
	}
}

func TestText_RedactsQuotedValuesWithSpaces(t *testing.T) {
	cases := map[string]string{
		`password: "my secret pass"`:   `password: "<redacted>"`,
		`secret='two words' next`:      `secret='<redacted>' next`,
		`{"token": "a b c", "x": "y"}`: `{"token": "<redacted>", "x": "y"}`,
		`password: "unterminated pass`: `password: "<redacted> pass`,
	}
	for in, want := range cases {
		if got := String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestText_KeepsQueryStringEmail(t *testing.T) {
	in := "https://example.com?email=user@domain.com"
	if got := String(in); got != in {
		t.Errorf("String(%q) = %q", in, got)
	}
	if got := String("https://user:pw@example.com/"); got != "https://<redacted>@example.com/" {
		t.Errorf("userinfo not redacted: %q", got)
	}
}
