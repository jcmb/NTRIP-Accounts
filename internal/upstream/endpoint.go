package upstream

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

type endpoint struct {
	RequestURI string
	DialAddr   string
	HostHeader string
	FullURL    string
}

func (c *Client) resolveEndpoint(pathQuery string) (endpoint, error) {
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return endpoint{}, err
	}
	if base.Scheme != "http" && base.Scheme != "https" {
		return endpoint{}, fmt.Errorf("unsupported upstream scheme %q", base.Scheme)
	}
	if base.Hostname() == "" {
		return endpoint{}, fmt.Errorf("upstream base URL missing host")
	}

	port := base.Port()
	if port == "" {
		if base.Scheme == "https" {
			port = "443"
		} else {
			port = "2101"
		}
	}
	dialAddr := net.JoinHostPort(base.Hostname(), port)
	hostHeader := base.Hostname()
	if port != "80" && port != "443" {
		hostHeader = net.JoinHostPort(base.Hostname(), port)
	}

	if !strings.HasPrefix(pathQuery, "/") {
		pathQuery = "/" + pathQuery
	}
	reqPath := pathQuery
	reqQuery := ""
	if idx := strings.Index(pathQuery, "?"); idx >= 0 {
		reqPath = pathQuery[:idx]
		reqQuery = pathQuery[idx+1:]
	}
	u := *base
	u.Path = reqPath
	u.RawQuery = reqQuery
	requestURI := u.RequestURI()
	if requestURI == "" {
		requestURI = "/"
	}

	return endpoint{
		RequestURI: requestURI,
		DialAddr:   dialAddr,
		HostHeader: hostHeader,
		FullURL:    u.String(),
	}, nil
}
