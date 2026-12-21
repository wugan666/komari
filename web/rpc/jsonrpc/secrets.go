package jsonrpc

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/komari-monitor/komari/internal/metricstore"
	"github.com/komari-monitor/komari/pkg/rpc"
)

// API keys carry the admin role whatever their scopes, so read methods that
// return secrets (agent tokens, discovery and share keys, database DSNs, OAuth
// client secrets, notification credentials) hide them from every API-key
// caller. Interactive admin sessions still see the real values, and writing
// "[REDACTED]" back keeps the stored value.

// isAPIKeyCaller reports whether the RPC caller authenticated with an API key.
func isAPIKeyCaller(ctx context.Context) bool {
	meta := rpc.MetaFromContext(ctx)
	return meta != nil && meta.Principal != nil && meta.Principal.IsAPIKey
}

func isSecretSettingKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	return isMaskedSecretKey(lower) || lower == strings.ToLower(metricstore.MetricDBDSNKey) || strings.HasSuffix(lower, "_dsn")
}

// redactSecretValues replaces non-empty string values of secret keys in place.
func redactSecretValues(values map[string]any) {
	for key, value := range values {
		if s, ok := value.(string); ok && s != "" && isSecretSettingKey(key) {
			values[key] = maskedRedacted
		}
	}
}

// copyRedacted returns a copy of values with secret strings redacted.
func copyRedacted(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	redactSecretValues(out)
	return out
}

// dropRedactedValues removes "[REDACTED]" placeholders so a write keeps the
// stored value.
func dropRedactedValues(values map[string]any) {
	for key, value := range values {
		if s, ok := value.(string); ok && s == maskedRedacted {
			delete(values, key)
		}
	}
}

// restoreRedactedValues puts the stored value back wherever an update carries
// the "[REDACTED]" placeholder.
func restoreRedactedValues(values, stored map[string]any) {
	for key, value := range values {
		if s, ok := value.(string); ok && s == maskedRedacted {
			if old, exists := stored[key]; exists {
				values[key] = old
			} else {
				delete(values, key)
			}
		}
	}
}

// redactJSONObject redacts secret fields of a JSON object string.
func redactJSONObject(raw string) string {
	var values map[string]any
	if err := json.Unmarshal([]byte(raw), &values); err != nil || values == nil {
		return raw
	}
	redactSecretValues(values)
	encoded, err := json.Marshal(values)
	if err != nil {
		return raw
	}
	return string(encoded)
}

// restoreRedactedJSON restores "[REDACTED]" fields of an incoming JSON object
// string from the stored JSON object string.
func restoreRedactedJSON(incoming, stored string) string {
	if !strings.Contains(incoming, maskedRedacted) {
		return incoming
	}
	var values, old map[string]any
	if err := json.Unmarshal([]byte(incoming), &values); err != nil || values == nil {
		return incoming
	}
	_ = json.Unmarshal([]byte(stored), &old)
	restoreRedactedValues(values, old)
	encoded, err := json.Marshal(values)
	if err != nil {
		return incoming
	}
	return string(encoded)
}
