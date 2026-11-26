package upstream

import (
	"encoding/base64"
	"fmt"
	"strings"
)

func formatHTTPRequestForLog(req string) string {
	var out []string
	for _, line := range strings.Split(req, "\r\n") {
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "authorization:") {
			value := strings.TrimSpace(line[strings.Index(line, ":")+1:])
			out = append(out, redactAuthorizationHeader(value))
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func redactAuthorizationHeader(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 6 && strings.EqualFold(value[:6], "Basic ") {
		token := strings.TrimSpace(value[6:])
		raw, err := base64.StdEncoding.DecodeString(token)
		if err != nil {
			return "Authorization: Basic <invalid-base64>"
		}
		user, _, _ := strings.Cut(string(raw), ":")
		if user == "" {
			return "Authorization: Basic ***"
		}
		return fmt.Sprintf("Authorization: Basic %s:***", user)
	}
	return "Authorization: " + value
}

func previewBody(body []byte, max int) string {
	if len(body) == 0 {
		return ""
	}
	if max <= 0 || len(body) <= max {
		return strings.TrimSpace(string(body))
	}
	return strings.TrimSpace(string(body[:max])) + "..."
}

func wirePreview(req string) string {
	return strings.ReplaceAll(req, "\r", "\\r")
}
