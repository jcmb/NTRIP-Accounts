package ntrip

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
)

const maxHeaderBytes = 64 * 1024

// Request is a parsed NTRIP client HTTP request.
type Request struct {
	Method     string
	Path       string
	Mountpoint string
	Headers    map[string][]string
	IsV1       bool
	Username   string
	Password   string
	HasAuth    bool
	NtripGGA   string
	RawHeader  string
	BodyPrefix []byte
}

// ReadRequest parses an NTRIP HTTP request from the connection.
func ReadRequest(reader *bufio.Reader) (Request, error) {
	line, err := readLine(reader)
	if err != nil {
		return Request{}, err
	}
	var raw strings.Builder
	raw.WriteString(line)
	raw.WriteString("\r\n")

	parts := strings.SplitN(line, " ", 3)
	if len(parts) < 2 {
		return Request{}, fmt.Errorf("invalid request line: %q", line)
	}
	req := Request{
		Method:  parts[0],
		Path:    parts[1],
		Headers: make(map[string][]string),
	}
	if len(parts) == 3 && strings.HasPrefix(parts[2], "HTTP/") {
		req.IsV1 = false
	} else {
		req.IsV1 = true
	}
	req.Mountpoint = strings.TrimPrefix(req.Path, "/")
	if idx := strings.Index(req.Mountpoint, "?"); idx >= 0 {
		req.Mountpoint = req.Mountpoint[:idx]
	}
	req.Mountpoint = strings.Trim(req.Mountpoint, "/")

	for {
		line, err := readLine(reader)
		if err != nil {
			return Request{}, err
		}
		raw.WriteString(line)
		raw.WriteString("\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := canonicalKey(strings.TrimSpace(name))
		val := strings.TrimSpace(value)
		req.Headers[key] = append(req.Headers[key], val)
	}
	req.RawHeader = raw.String()

	if reader.Buffered() > 0 {
		n := reader.Buffered()
		peek, _ := reader.Peek(n)
		req.BodyPrefix = append([]byte(nil), peek...)
	}

	if auth := first(req.Headers, "Authorization"); auth != "" {
		user, pass, ok := parseBasicAuth(auth)
		if ok && (user != "" || pass != "") {
			req.HasAuth = true
			req.Username = user
			req.Password = pass
		} else {
			// Clients sometimes send "Authorization: Basic" (or Basic with empty
			// user/pass). Treat that as unauthenticated and drop the header so it
			// is not forwarded to IBSS (which returns 500 for empty Basic).
			deleteHeader(req.Headers, "Authorization")
		}
	}
	req.NtripGGA = first(req.Headers, "Ntrip-GGA")
	return req, nil
}

// parseBasicAuth extracts username/password from an Authorization header value.
// ok is false when the scheme is not Basic or the payload is missing/invalid.
func parseBasicAuth(auth string) (username, password string, ok bool) {
	const prefix = "basic "
	if len(auth) < len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		// "Basic" with no space/payload
		if strings.EqualFold(strings.TrimSpace(auth), "Basic") {
			return "", "", false
		}
		return "", "", false
	}
	payload := strings.TrimSpace(auth[len(prefix):])
	if payload == "" {
		return "", "", false
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", "", false
	}
	user, pass, _ := strings.Cut(string(decoded), ":")
	return user, pass, true
}

func deleteHeader(h map[string][]string, key string) {
	for k := range h {
		if strings.EqualFold(k, key) {
			delete(h, k)
		}
	}
}

func (r Request) FormatForLog() string {
	return formatHTTPRequestForLog(r.RawHeader)
}

func WriteSourcetableResponse(w io.Writer, body string, v1 bool) error {
	if v1 {
		_, err := fmt.Fprintf(w, "SOURCETABLE 200 OK\r\nContent-Type: text/plain\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		return err
	}
	_, err := fmt.Fprintf(w, "HTTP/1.1 200 OK\r\nNtrip-Version: Ntrip/2.0\r\nContent-Type: gnss/sourcetable\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
	return err
}

func WriteStreamOK(w io.Writer, v1 bool) error {
	if v1 {
		_, err := io.WriteString(w, "ICY 200 OK\r\n\r\n")
		return err
	}
	_, err := io.WriteString(w, "HTTP/1.1 200 OK\r\nNtrip-Version: Ntrip/2.0\r\nContent-Type: gnss/data\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n\r\n")
	return err
}

func WriteError(w io.Writer, code int, message string, v1 bool) error {
	if v1 && code == 401 {
		_, err := io.WriteString(w, "ERROR - Bad Password\r\n")
		return err
	}
	body := message
	if body == "" {
		body = "error"
	}
	_, err := fmt.Fprintf(w, "HTTP/1.1 %d %s\r\nContent-Type: text/plain\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", code, body, len(body), body)
	return err
}

type ChunkedWriter struct {
	w io.Writer
}

func NewChunkedWriter(w io.Writer) *ChunkedWriter {
	return &ChunkedWriter{w: w}
}

func (c *ChunkedWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if _, err := fmt.Fprintf(c.w, "%X\r\n", len(p)); err != nil {
		return 0, err
	}
	n, err := c.w.Write(p)
	if err != nil {
		return n, err
	}
	if _, err := io.WriteString(c.w, "\r\n"); err != nil {
		return n, err
	}
	return n, nil
}

func (c *ChunkedWriter) Close() error {
	_, err := io.WriteString(c.w, "0\r\n\r\n")
	return err
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if len(line) > maxHeaderBytes {
		return "", fmt.Errorf("header line too long")
	}
	return line, nil
}

func canonicalKey(key string) string {
	parts := strings.Split(strings.ToLower(key), "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "-")
}

func first(h map[string][]string, key string) string {
	for k, vals := range h {
		if strings.EqualFold(k, key) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}
