package middleware

import (
	"encoding/json"
	"encoding/xml"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

const redactedValue = "[REDACTED]"

func containsName(name string, defaults, extra []string) bool {
	name = strings.ToLower(name)
	for _, names := range [][]string{defaults, extra} {
		for _, part := range names {
			if part != "" && strings.Contains(name, strings.ToLower(part)) {
				return true
			}
		}
	}
	return false
}

func secretKey(key string, extra []string) bool {
	return containsName(key, []string{"secret", "token", "password", "key", "authorization", "signature"}, extra)
}

func formatHeaders(h http.Header, extra ...string) map[string]string {
	out := make(map[string]string, len(h))
	for key, values := range h {
		if containsName(key, []string{"authorization", "cookie", "token", "secret", "signature", "password", "key"}, extra) {
			out[key] = redactedValue
		} else if len(values) > 0 {
			out[key] = values[0]
		}
	}
	return out
}

func redactURL(raw string, extra ...string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return redactedValue
	}
	if u.User != nil {
		u.User = url.User(redactedValue)
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		u.RawQuery = "redacted=" + url.QueryEscape(redactedValue)
	} else {
		for key := range values {
			lower := strings.ToLower(key)
			if lower == "sig" || lower == "signature" || lower == "token" || lower == "code" || lower == "key" || lower == "password" || containsName(key, []string{"secret", "token"}, extra) {
				values[key] = []string{redactedValue}
			}
		}
		u.RawQuery = values.Encode()
	}
	u.Fragment = ""
	return u.String()
}

func formatFormValues(f url.Values, extra ...string) map[string]string {
	out := make(map[string]string, len(f))
	for key, values := range f {
		if secretKey(key, extra) {
			out[key] = redactedValue
		} else {
			out[key] = strings.Join(values, ",")
		}
	}
	return out
}

func redactJSONSecrets(v interface{}, extra ...string) interface{} {
	switch typed := v.(type) {
	case map[string]interface{}:
		for key, value := range typed {
			if secretKey(key, extra) {
				typed[key] = redactedValue
			} else {
				typed[key] = redactJSONSecrets(value, extra...)
			}
		}
	case []interface{}:
		for i, value := range typed {
			typed[i] = redactJSONSecrets(value, extra...)
		}
	}
	return v
}

// parseBody fails closed for malformed or unsupported bodies: raw credentials never reach a logger.
func parseBody(raw string, contentType string, extra ...string) interface{} {
	body, _ := parseBodyForLog(raw, contentType, extra...)
	return body
}

func parseBodyForLog(raw string, contentType string, extra ...string) (interface{}, error) {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return redactedValue, nil
	}
	switch {
	case mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"):
		var out interface{}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return redactedValue, err
		}
		return redactJSONSecrets(out, extra...), nil
	case mediaType == "application/x-www-form-urlencoded":
		values, err := url.ParseQuery(raw)
		if err != nil {
			return redactedValue, err
		}
		return formatFormValues(values, extra...), nil
	case mediaType == "application/xml" || mediaType == "text/xml":
		var out interface{}
		return redactedValue, xml.Unmarshal([]byte(raw), &out)
	}
	return redactedValue, nil
}
