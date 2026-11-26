package ntrip

import (
	"bufio"
	"encoding/base64"
	"strings"
	"testing"
)

func TestReadRequestEmptyBasicAuthTreatedAsNoAuth(t *testing.T) {
	cases := []struct {
		name string
		auth string
	}{
		{"bare Basic", "Basic"},
		{"Basic with space only", "Basic "},
		{"empty user and pass", "Basic " + base64.StdEncoding.EncodeToString([]byte(":"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := "GET / HTTP/1.1\r\nHost: example\r\nAuthorization: " + tc.auth + "\r\n\r\n"
			req, err := ReadRequest(bufio.NewReader(strings.NewReader(raw)))
			if err != nil {
				t.Fatal(err)
			}
			if req.HasAuth {
				t.Fatal("expected HasAuth=false for empty Basic")
			}
			if first(req.Headers, "Authorization") != "" {
				t.Fatal("empty Authorization should be stripped from headers")
			}
		})
	}
}

func TestReadRequestRealBasicAuth(t *testing.T) {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:secret"))
	raw := "GET /mp HTTP/1.1\r\nHost: example\r\nAuthorization: " + auth + "\r\n\r\n"
	req, err := ReadRequest(bufio.NewReader(strings.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if !req.HasAuth || req.Username != "user" || req.Password != "secret" {
		t.Fatalf("got has=%v user=%q pass=%q", req.HasAuth, req.Username, req.Password)
	}
}
