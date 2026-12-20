package resource

import (
	"maps"
	"strings"
)

var sensitiveFieldSubstrings = []string{
	"password",
	"passwd",
	"secret",
	"token",
	"apikey",
	"api_key",
	"privatekey",
	"private_key",
	"accesskey",
	"access_key",
	"credential",
	"connectionstring",
	"dsn",
	"tls.key",
	"ca.key",
	"clientsecret",
	"authkey",
	"signingkey",
	"encryptionkey",
	"masterkey",
	"passphrase",
}

// IsSensitiveFieldPath reports whether a JSON pointer path refers to a Secret
// payload or a commonly sensitive credential key.
func IsSensitiveFieldPath(apiVersion, kind, path string) bool {
	if apiVersion == "v1" && kind == "Secret" {
		if path == "/data" || path == "/stringData" || strings.HasPrefix(path, "/data/") || strings.HasPrefix(path, "/stringData/") {
			return true
		}
	}
	lower := strings.ToLower(path)
	segments := strings.Split(lower, "/")
	for i := len(segments) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(segments[i])
		if seg == "" {
			continue
		}
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		for _, sub := range sensitiveFieldSubstrings {
			if strings.Contains(seg, sub) {
				return true
			}
		}
	}
	return false
}

// RedactSensitiveMap returns a deep copy of obj with sensitive leaf values
// replaced by "[redacted]".
func RedactSensitiveMap(apiVersion, kind string, obj map[string]any) map[string]any {
	if obj == nil {
		return nil
	}
	out := redactAny(apiVersion, kind, "", obj)
	if m, ok := out.(map[string]any); ok {
		return m
	}
	return maps.Clone(obj)
}

func redactAny(apiVersion, kind, prefix string, value any) any {
	switch typed := value.(type) {
	case map[string]any:
		res := make(map[string]any, len(typed))
		for k, v := range typed {
			escaped := strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
			childPath := prefix + "/" + escaped
			if IsSensitiveFieldPath(apiVersion, kind, childPath) {
				if _, isMap := v.(map[string]any); isMap && apiVersion == "v1" && kind == "Secret" && (childPath == "/data" || childPath == "/stringData") {
					res[k] = redactAny(apiVersion, kind, childPath, v)
					continue
				}
				res[k] = "[redacted]"
				continue
			}
			res[k] = redactAny(apiVersion, kind, childPath, v)
		}
		return res
	case []any:
		res := make([]any, len(typed))
		for i, v := range typed {
			res[i] = redactAny(apiVersion, kind, prefix, v)
		}
		return res
	default:
		if prefix != "" && IsSensitiveFieldPath(apiVersion, kind, prefix) {
			return "[redacted]"
		}
		return value
	}
}
