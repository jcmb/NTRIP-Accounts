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
		if len(vals) == 1 {
			out[key] = vals[0]
		} else {
			out[key] = strings.Join(vals, ", ")
		}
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

func sortedHeaderKeys(headers map[string]string) []string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
