package upstream

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http/httputil"
	"strings"
	"time"

	ntrip "github.com/peinser/go-ntrip"
)

// Credentials holds NTRIP basic-auth credentials.
type Credentials struct {
	Username string
	Password string
}

// ErrorResponse is an upstream HTTP error to forward to the client.
type ErrorResponse struct {
	StatusLine   string
	Code         int
	Header       map[string][]string
	Body         []byte
	Raw          []byte
	DialAddr     string
	FullURL      string
	UserAgent    string
	Username     string
	PasswordLen  int
	RequestExact string // outbound HTTP as sent (Authorization password redacted)
	RequestWire  string // same with \r visible
}

func (e *ErrorResponse) Error() string {
	return e.UserMessage()
}

// UserMessage is a short status for the admin UI (details belong in logs).
func (e *ErrorResponse) UserMessage() string {
	if e == nil {
		return "Upstream request failed. See server log for details."
	}
	if e.Code == 401 {
		return "invalid username/password"
	}
	if e.Code > 0 {
		return fmt.Sprintf("Upstream returned HTTP %d. See server log for details.", e.Code)
	}
	if e.StatusLine != "" {
		return fmt.Sprintf("Upstream error (%s). See server log for details.", e.StatusLine)
	}
	return "Upstream request failed. See server log for details."
}

// Detail returns a compact diagnostic string for logs.
func (e *ErrorResponse) Detail() string {
	if e == nil {
		return "upstream error"
	}
	var b strings.Builder
	if e.FullURL != "" {
		fmt.Fprintf(&b, "url=%s", e.FullURL)
	} else if e.DialAddr != "" {
		fmt.Fprintf(&b, "dial=%s", e.DialAddr)
	} else {
		b.WriteString("upstream")
	}
	if e.Username != "" {
		fmt.Fprintf(&b, " user=%q", e.Username)
	}
	fmt.Fprintf(&b, " password_len=%d", e.PasswordLen)
	if e.UserAgent != "" {
		fmt.Fprintf(&b, " ua=%q", e.UserAgent)
	}
	if e.StatusLine != "" {
		fmt.Fprintf(&b, " status=%q", e.StatusLine)
	} else if e.Code > 0 {
		fmt.Fprintf(&b, " http=%d", e.Code)
	}
	body := strings.TrimSpace(string(e.Body))
	if body != "" {
		if len(body) > 300 {
			body = body[:300] + "..."
		}
		body = strings.ReplaceAll(body, "\r\n", " ")
		body = strings.ReplaceAll(body, "\n", " ")
		fmt.Fprintf(&b, " body=%q", body)
	}
	return b.String()
}

// Stream is an upstream correction stream.
type Stream struct {
	conn         net.Conn
	reader       io.Reader
	writeTimeout time.Duration
}

func (s *Stream) Read(p []byte) (int, error) {
	return s.reader.Read(p)
}

func (s *Stream) WriteGGA(sentence string) error {
	sentence = strings.TrimRight(strings.TrimSpace(sentence), "\r\n")
	if err := ntrip.ValidateGGA(sentence); err != nil {
		return err
	}
	data := []byte(sentence + "\r\n")
	if s.writeTimeout > 0 {
		_ = s.conn.SetWriteDeadline(time.Now().Add(s.writeTimeout))
		defer s.conn.SetWriteDeadline(time.Time{})
	}
	_, err := s.conn.Write(data)
	return err
}

func (s *Stream) Close() error {
	return s.conn.Close()
}

// Client connects to the upstream Trimble caster.
type Client struct {
	BaseURL     string
	UserAgent   string
	DialTimeout time.Duration
	Logger      *slog.Logger
	LogWire     bool
}

func (c *Client) dialTimeout() time.Duration {
	if c.DialTimeout > 0 {
		return c.DialTimeout
	}
	return 10 * time.Second
}

func (c *Client) info(msg string, args ...any) {
	if c.Logger != nil {
		c.Logger.Info(msg, args...)
	}
}

func (c *Client) debug(msg string, args ...any) {
	if c.Logger != nil {
		c.Logger.Debug(msg, args...)
	}
}

func (c *Client) logOutboundRequest(req string, ep endpoint) {
	if c.Logger == nil {
		return
	}
	c.Logger.Debug("upstream outbound HTTP exact",
		"dial_addr", ep.DialAddr,
		"full_url", ep.FullURL,
		"request_uri", ep.RequestURI,
		"host_header", ep.HostHeader,
		"bytes_on_wire", len(req),
		"request", formatHTTPRequestForLog(req),
	)
	if c.LogWire {
		c.Logger.Debug("upstream outbound HTTP wire",
			"dial_addr", ep.DialAddr,
			"request_uri", ep.RequestURI,
			"wire", wirePreview(req),
		)
	}
}

// FetchRaw performs an upstream GET and returns the response body.
// A blank body with HTTP 2xx is success (expected for some IBSS credential refreshes).
func (c *Client) FetchRaw(ctx context.Context, pathQuery string, cred Credentials, clientHeaders map[string][]string) ([]byte, *ErrorResponse, error) {
	body, _, er, err := c.fetchGETBody(ctx, pathQuery, cred, clientHeaders, nil)
	if err != nil {
		return nil, nil, err
	}
	if er != nil {
		return nil, er, nil
	}
	return body, nil, nil
}

// ProbeSourcetable checks caster reachability with credentials.
// Blank sourcetable bodies are treated as success.
func (c *Client) ProbeSourcetable(ctx context.Context, cred Credentials) error {
	_, er, err := c.FetchRaw(ctx, "/", cred, nil)
	if err != nil {
		return err
	}
	if er != nil {
		return er
	}
	return nil
}

// FetchSourcetableStreams parses STR entries from an upstream sourcetable.
// Blank bodies return an empty slice without error (import may find nothing).
func (c *Client) FetchSourcetableStreams(ctx context.Context, cred Credentials) ([]ntrip.StreamEntry, []byte, *ErrorResponse, error) {
	body, er, err := c.FetchRaw(ctx, "/", cred, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	if er != nil {
		return nil, nil, er, nil
	}
	if len(body) == 0 || !strings.Contains(string(body), "STR;") {
		return nil, body, nil, nil
	}
	st, err := ntrip.ParseSourcetable(string(body))
	if err != nil {
		return nil, body, nil, err
	}
	return st.Streams, body, nil, nil
}

func (c *Client) fetchGETBody(ctx context.Context, pathQuery string, cred Credentials, clientHeaders map[string][]string, overrides map[string]string) ([]byte, httpResponse, *ErrorResponse, error) {
	ep, err := c.resolveEndpoint(pathQuery)
	if err != nil {
		return nil, httpResponse{}, nil, err
	}

	c.info("upstream TCP dial starting",
		"op", "fetch_body",
		"dial_addr", ep.DialAddr,
		"host_header", ep.HostHeader,
		"request_uri", ep.RequestURI,
		"full_url", ep.FullURL,
		"user", cred.Username,
	)

	conn, err := (&net.Dialer{Timeout: c.dialTimeout()}).DialContext(ctx, "tcp", ep.DialAddr)
	if err != nil {
		c.info("upstream TCP dial failed", "dial_addr", ep.DialAddr, "error", err)
		return nil, httpResponse{}, nil, err
	}
	defer conn.Close()

	headers := mergeUpstreamHeaders(clientHeaders, cred, c.UserAgent, overrides)
	req := buildGET(ep.RequestURI, ep.HostHeader, headers)
	c.logOutboundRequest(req, ep)

	if _, err := conn.Write([]byte(req)); err != nil {
		c.info("upstream write failed", "dial_addr", ep.DialAddr, "error", err)
		return nil, httpResponse{}, nil, err
	}

	reader := bufio.NewReaderSize(conn, 32*1024)
	resp, err := readHTTPResponse(reader)
	if err != nil {
		c.info("upstream read response failed", "dial_addr", ep.DialAddr, "error", err)
		return nil, httpResponse{}, nil, err
	}

	c.info("upstream HTTP response headers",
		"request_uri", ep.RequestURI,
		"status", resp.StatusLine,
		"http_code", resp.Code,
		"chunked", transferChunked(resp.Header),
	)

	bodyReader := io.Reader(&bufConn{Conn: conn, reader: reader})
	if transferChunked(resp.Header) {
		bodyReader = httputil.NewChunkedReader(bodyReader)
	}
	body, err := io.ReadAll(bodyReader)
	if err != nil {
		c.info("upstream read body failed", "request_uri", ep.RequestURI, "error", err)
		return nil, httpResponse{}, nil, err
	}

	c.debug("upstream HTTP response body",
		"request_uri", ep.RequestURI,
		"bytes", len(body),
		"preview", previewBody(body, 512),
	)

	if resp.Code < 200 || resp.Code > 299 {
		er := &ErrorResponse{
			StatusLine:   resp.StatusLine,
			Code:         resp.Code,
			Header:       resp.Header,
			Body:         body,
			Raw:          append(resp.RawHeader, body...),
			DialAddr:     ep.DialAddr,
			FullURL:      ep.FullURL,
			UserAgent:    c.UserAgent,
			Username:     cred.Username,
			PasswordLen:  len(cred.Password),
			RequestExact: formatHTTPRequestForLog(req),
			RequestWire:  wirePreview(req),
		}
		c.logUpstreamFailure("fetch_body", er, string(resp.RawHeader))
		return nil, resp, er, nil
	}
	return body, resp, nil, nil
}

func (c *Client) logUpstreamFailure(op string, er *ErrorResponse, responseHeader string) {
	if c.Logger == nil || er == nil {
		return
	}
	c.Logger.Warn("upstream request failed",
		"op", op,
		"dial_addr", er.DialAddr,
		"full_url", er.FullURL,
		"user", er.Username,
		"password_len", er.PasswordLen,
		"user_agent", er.UserAgent,
		"http_code", er.Code,
		"status", er.StatusLine,
		"response_headers", strings.TrimSpace(responseHeader),
		"response_body", previewBody(er.Body, 1024),
		"request_sent", er.RequestExact,
		"request_wire", er.RequestWire,
	)
}

// Connect opens a rover stream at pathQuery.
func (c *Client) Connect(ctx context.Context, pathQuery string, cred Credentials, clientHeaders map[string][]string, overrides map[string]string) (*Stream, *ErrorResponse, error) {
	ep, err := c.resolveEndpoint(pathQuery)
	if err != nil {
		return nil, nil, err
	}

	c.info("upstream TCP dial starting",
		"op", "stream",
		"dial_addr", ep.DialAddr,
		"host_header", ep.HostHeader,
		"request_uri", ep.RequestURI,
		"full_url", ep.FullURL,
		"user", cred.Username,
	)

	conn, err := (&net.Dialer{Timeout: c.dialTimeout()}).DialContext(ctx, "tcp", ep.DialAddr)
	if err != nil {
		c.info("upstream TCP dial failed", "dial_addr", ep.DialAddr, "error", err)
		return nil, nil, err
	}

	headers := mergeUpstreamHeaders(clientHeaders, cred, c.UserAgent, overrides)
	req := buildGET(ep.RequestURI, ep.HostHeader, headers)
	c.logOutboundRequest(req, ep)

	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		c.info("upstream write failed", "dial_addr", ep.DialAddr, "error", err)
		return nil, nil, err
	}
	reader := bufio.NewReaderSize(conn, 32*1024)
	resp, err := readHTTPResponse(reader)
	if err != nil {
		conn.Close()
		c.info("upstream read response failed", "dial_addr", ep.DialAddr, "error", err)
		return nil, nil, err
	}

	c.info("upstream HTTP response headers",
		"request_uri", ep.RequestURI,
		"status", resp.StatusLine,
		"http_code", resp.Code,
		"chunked", transferChunked(resp.Header),
	)

	if resp.Code < 200 || resp.Code > 299 {
		body, _ := io.ReadAll(reader)
		er := &ErrorResponse{
			StatusLine:   resp.StatusLine,
			Code:         resp.Code,
			Header:       resp.Header,
			Body:         body,
			Raw:          append(resp.RawHeader, body...),
			DialAddr:     ep.DialAddr,
			FullURL:      ep.FullURL,
			UserAgent:    c.UserAgent,
			Username:     cred.Username,
			PasswordLen:  len(cred.Password),
			RequestExact: formatHTTPRequestForLog(req),
			RequestWire:  wirePreview(req),
		}
		c.logUpstreamFailure("stream", er, string(resp.RawHeader))
		conn.Close()
		return nil, er, nil
	}
	body := &bufConn{Conn: conn, reader: reader}
	streamReader := io.Reader(body)
	if transferChunked(resp.Header) {
		streamReader = httputil.NewChunkedReader(body)
	}
	c.info("upstream stream established", "request_uri", ep.RequestURI, "dial_addr", ep.DialAddr)
	return &Stream{conn: conn, reader: streamReader, writeTimeout: c.dialTimeout()}, nil, nil
}

// ConnectPassthrough forwards the client path and headers upstream.
// Client Authorization is passed through when present; no credentials are injected.
func (c *Client) ConnectPassthrough(ctx context.Context, pathQuery string, clientHeaders map[string][]string) (*Stream, *ErrorResponse, error) {
	if !strings.HasPrefix(pathQuery, "/") {
		pathQuery = "/" + pathQuery
	}
	return c.Connect(ctx, pathQuery, Credentials{}, clientHeaders, nil)
}

type httpResponse struct {
	StatusLine string
	Code       int
	Header     map[string][]string
	RawHeader  []byte
}

func readHTTPResponse(r *bufio.Reader) (httpResponse, error) {
	var rawHeader strings.Builder
	statusLine, err := readLine(r)
	if err != nil {
		return httpResponse{}, err
	}
	rawHeader.WriteString(statusLine + "\r\n")
	code := parseStatusCode(statusLine)
	header := make(map[string][]string)
	for {
		line, err := readLine(r)
		if err != nil {
			return httpResponse{}, err
		}
		rawHeader.WriteString(line + "\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := canonicalHeader(strings.TrimSpace(name))
		header[key] = append(header[key], strings.TrimSpace(value))
	}
	return httpResponse{
		StatusLine: statusLine,
		Code:       code,
		Header:     header,
		RawHeader:  []byte(rawHeader.String()),
	}, nil
}

func parseStatusCode(line string) int {
	if strings.HasPrefix(line, "SOURCETABLE ") || strings.HasPrefix(line, "ICY ") {
		parts := strings.SplitN(line, " ", 3)
		if len(parts) >= 2 {
			var code int
			if _, err := fmt.Sscanf(parts[1], "%d", &code); err == nil {
				return code
			}
		}
		return 200
	}
	parts := strings.SplitN(line, " ", 3)
	if len(parts) >= 2 {
		var code int
		if _, err := fmt.Sscanf(parts[1], "%d", &code); err == nil {
			return code
		}
	}
	return 0
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func canonicalHeader(name string) string {
	parts := strings.Split(strings.ToLower(name), "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "-")
}

func transferChunked(h map[string][]string) bool {
	for _, v := range h["Transfer-Encoding"] {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "chunked") {
				return true
			}
		}
	}
	return false
}

func buildGET(requestURI, hostHeader string, headers map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\n", requestURI)
	fmt.Fprintf(&b, "Host: %s\r\n", hostHeader)
	fmt.Fprintf(&b, "Connection: close\r\n")
	for _, key := range sortedHeaderKeys(headers) {
		fmt.Fprintf(&b, "%s: %s\r\n", key, headers[key])
	}
	b.WriteString("\r\n")
	return b.String()
}

// FormatErrorResponse builds bytes to send to the client for an upstream error.
func FormatErrorResponse(er *ErrorResponse) []byte {
	if len(er.Raw) > 0 {
		return er.Raw
	}
	var b strings.Builder
	if er.StatusLine != "" {
		b.WriteString(er.StatusLine + "\r\n")
	} else {
		b.WriteString("HTTP/1.1 502 Bad Gateway\r\n")
	}
	for k, vals := range er.Header {
		for _, v := range vals {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	if len(er.Body) > 0 {
		fmt.Fprintf(&b, "Content-Length: %d\r\n", len(er.Body))
	}
	b.WriteString("\r\n")
	b.Write(er.Body)
	return []byte(b.String())
}

type bufConn struct {
	net.Conn
	reader *bufio.Reader
}

func (b *bufConn) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}
