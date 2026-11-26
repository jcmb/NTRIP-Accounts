package upstream

import "testing"

func TestMergeUpstreamHeadersDropsEmptyBasic(t *testing.T) {
	out := mergeUpstreamHeaders(map[string][]string{
		"Authorization": {"Basic"},
		"Accept":        {"*/*"},
	}, Credentials{}, "NTRIP-JCMBsoft-3rd-Party", nil)
	if _, ok := out["Authorization"]; ok {
		t.Fatalf("empty Basic should be dropped, got %q", out["Authorization"])
	}
	if out["Accept"] != "*/*" {
		t.Fatal("Accept should be kept")
	}
}

func TestMergeUpstreamHeadersKeepsRealBasic(t *testing.T) {
	out := mergeUpstreamHeaders(map[string][]string{
		"Authorization": {"Basic dXNlcjpzZWNyZXQ="},
	}, Credentials{}, "ua", nil)
	if out["Authorization"] != "Basic dXNlcjpzZWNyZXQ=" {
		t.Fatalf("got %q", out["Authorization"])
	}
}

func TestMeaningfulBasicAuth(t *testing.T) {
	if meaningfulBasicAuth("Basic") || meaningfulBasicAuth("Basic ") || meaningfulBasicAuth("Basic Og==") {
		t.Fatal("empty Basic should not be meaningful")
	}
	if !meaningfulBasicAuth("Basic dXNlcjpzZWNyZXQ=") {
		t.Fatal("real Basic should be meaningful")
	}
}
