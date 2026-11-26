package upstream

import (
	"encoding/base64"
	"sort"
	"strings"
)

// mergeUpstreamHeaders builds upstream request headers.
// User-Agent is always forced to the configured proxy identity.
// Authorization from the client is kept when present; otherwise credentials are used.
func mergeUpstreamHeaders(client map[string][]string, cred Credentials, userAgent string, overrides map[string]string) map[string]string {
	out := make(map[string]string)

	for key, vals := range client {
		if skipClientHeader(key) {
			continue
		}
		if len(vals) == 0 {
			continue
		}
		val := vals[0]
		if len(vals) > 1 {
			val = strings.Join(vals, ", ")
		}
		// Never forward empty/malformed Basic auth to IBSS.
		if strings.EqualFold(key, "Authorization") && !meaningfulBasicAuth(val) {
			continue
		}
		out[key] = val
	}

	for key, val := range overrides {
		if val == "" {
			continue
		}
		out[key] = val
	}

	if userAgent != "" {
		out["User-Agent"] = userAgent
	}
	if _, ok := out["Authorization"]; !ok && (cred.Username != "" || cred.Password != "") {
		out["Authorization"] = basicAuth(cred.Username, cred.Password)
	}
	if _, ok := out["Ntrip-Version"]; !ok {
		out["Ntrip-Version"] = "Ntrip/2.0"
	}

	return out
}

func skipClientHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "host", "connection", "keep-alive",
		"proxy-authenticate", "proxy-authorization",
		"te", "trailers", "transfer-encoding", "upgrade", "content-length",
		"user-agent":
		return true
	}
	return false
}

func basicAuth(username, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func meaningfulBasicAuth(auth string) bool {
	const prefix = "basic "
	if len(auth) < len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return strings.TrimSpace(auth) != "" && !strings.EqualFold(strings.TrimSpace(auth), "Basic")
	}
	payload := strings.TrimSpace(auth[len(prefix):])
	if payload == "" {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return false
	}
	user, pass, _ := strings.Cut(string(decoded), ":")
	return user != "" || pass != ""
}

func sortedHeaderKeys(headers map[string]string) []string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
