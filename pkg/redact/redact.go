/**

Copyright 2024 F5, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

**/

// Package redact removes credentials that are embedded in collected text. It is best effort: it targets common
// patterns (URL credentials, bearer tokens, JWTs, key=value pairs and literal values of sensitive NGINX directives)
// and does not guarantee that a package is free of sensitive data.
package redact

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
)

const placeholder = "<redacted>"

var (
	urlUserinfo = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/\s"'@?#]+@`)

	authToken = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9+/=._~-]{16,}`)

	// Authorization: <scheme> <credentials> or authorization=<credentials>, with any credential length.
	authHeader = regexp.MustCompile(`(?i)(\bauthorization["']?\s*[:=]\s*["']?(?:bearer\s+|basic\s+)?)([^\s"';,&]+)`)

	jwt = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`)

	// proxy_set_header with a literal value for a credential-like header. Values taken from a variable ($...) are
	// kept because they carry no secret.
	proxySetHeader = regexp.MustCompile(`(?i)(proxy_set_header\s+(?:proxy-authorization|authorization|[a-z0-9-]*(?:api-?key|token|secret|password)[a-z0-9-]*)\s+)(["']?)([^$\s;"'][^;"'\n]*)`)

	// set $variable literal, where the variable name looks like a credential.
	setVariable = regexp.MustCompile(`(?i)(\bset\s+\$[a-z0-9_]*(?:password|passwd|secret|token|api_?key)[a-z0-9_]*\s+)(["']?)([^$\s;"'][^;"'\n]*)`)

	// key: value or key=value, where the key ends with a credential-like word. Keys such as "tokenpath" or
	// "secretRef" do not end with the word and are kept, as are file paths in directives without a separator.
	// The value is a quoted string (which may hold spaces) or a run of characters up to the next delimiter. Groups
	// 3 to 5 capture the opening quote of each form, so the replacement can keep the quotes.
	keyValue = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:password|passwd|secret|api[_-]?key|access[_-]?key|token))(["']?\s*[:=]\s*)(?:(")[^"\n]*"|(')[^'\n]*'|(["']?)[^\s"';,&]+)`)

	// sensitiveKey matches JSON object keys whose string and number values are credentials.
	sensitiveKey = regexp.MustCompile(`(?i)(?:password|passwd|secret|api[_-]?key|access[_-]?key|token|authorization)$`)
)

// Text redacts credentials embedded in free text, such as NGINX configuration, logs and snippets.
func Text(data []byte) []byte {
	data = urlUserinfo.ReplaceAll(data, []byte("${1}"+placeholder+"@"))
	data = jwt.ReplaceAll(data, []byte(placeholder))
	data = authToken.ReplaceAll(data, []byte("${1} "+placeholder))
	data = authHeader.ReplaceAll(data, []byte("${1}"+placeholder))
	data = proxySetHeader.ReplaceAll(data, []byte("${1}${2}"+placeholder))
	data = setVariable.ReplaceAll(data, []byte("${1}${2}"+placeholder))
	data = keyValue.ReplaceAll(data, []byte("${1}${2}${3}${4}${5}"+placeholder+"${3}${4}"))
	return data
}

// String is Text for strings.
func String(s string) string {
	return string(Text([]byte(s)))
}

// JSON redacts every string value of a JSON document and returns it indented. JSON structure, keys and numbers
// are preserved. If data is not valid JSON, it is redacted as text instead.
func JSON(data []byte) []byte {
	document, ok := decodeJSON(data)
	if !ok {
		return Text(data)
	}

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(redactValue(document)); err != nil {
		return Text(data)
	}
	return bytes.TrimRight(out.Bytes(), "\n")
}

// decodeJSON decodes data only if it consists of exactly one JSON value, so that text which merely starts with
// JSON, such as "[1] OOMKilled", is never truncated.
func decodeJSON(data []byte) (any, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return value, true
}

// isSecretValue reports whether value is a non-empty string or number held under a credential-like key.
func isSecretValue(key string, value any) bool {
	switch v := value.(type) {
	case string:
		if v == "" {
			return false
		}
	case json.Number:
	default:
		return false
	}
	return sensitiveKey.MatchString(key)
}

func redactValue(value any) any {
	switch v := value.(type) {
	case string:
		return redactString(v)
	case []any:
		for i := range v {
			v[i] = redactValue(v[i])
		}
	case map[string]any:
		for key := range v {
			if isSecretValue(key, v[key]) {
				v[key] = placeholder
			} else {
				v[key] = redactValue(v[key])
			}
		}
	}
	return value
}

// redactString redacts a string value. Strings that hold a JSON object or array, such as the
// kubectl.kubernetes.io/last-applied-configuration annotation, are parsed and redacted structurally, because
// escaped quotes inside them defeat the text patterns.
func redactString(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) > 1 && (trimmed[0] == '{' || trimmed[0] == '[') {
		if nested, ok := decodeJSON([]byte(trimmed)); ok {
			var out bytes.Buffer
			encoder := json.NewEncoder(&out)
			encoder.SetEscapeHTML(false)
			if err := encoder.Encode(redactValue(nested)); err == nil {
				return strings.TrimRight(out.String(), "\n")
			}
		}
	}
	return String(s)
}
