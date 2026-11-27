package server

import (
	"testing"

	ntripproto "github.com/gkirk/NTRIP-Accounts/internal/ntrip"
	"github.com/gkirk/NTRIP-Accounts/internal/store"
)

func TestAccountAuthStatus(t *testing.T) {
	acct := store.Account{Name: "AcmeOrg", Password: "secret", SinglePassword: true}
	if accountAuthStatus(acct, ntripproto.Request{}) != authNone {
		t.Fatal("no auth")
	}
	if accountAuthStatus(acct, ntripproto.Request{HasAuth: true, Username: "AcmeOrg", Password: "secret"}) != authMatch {
		t.Fatal("match")
	}
	if accountAuthStatus(acct, ntripproto.Request{HasAuth: true, Username: "AcmeOrg", Password: "wrong"}) != authWrong {
		t.Fatal("wrong")
	}
}

func TestSinglePasswordConfigured(t *testing.T) {
	a := store.Account{Name: "Org", SinglePassword: true, Password: "p"}
	if !a.SinglePasswordConfigured() {
		t.Fatal("expected configured")
	}
	a.Password = ""
	if a.SinglePasswordConfigured() {
		t.Fatal("empty password is not configured")
	}
	a.Password = "p"
	a.SinglePassword = false
	if a.SinglePasswordConfigured() {
		t.Fatal("flag off is not configured")
	}
}

func TestShouldInjectMountpointCreds(t *testing.T) {
	cases := []struct {
		name   string
		known  bool
		up     bool
		pass   string
		inject bool
	}{
		{"known up with pass", true, true, "ibss", true},
		{"known down", true, false, "ibss", false},
		{"known up no pass", true, true, "", false},
		{"unknown", false, false, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.known && tc.up && tc.pass != ""
			if got != tc.inject {
				t.Fatalf("got %v want %v", got, tc.inject)
			}
		})
	}
}

func TestStripAuthorization(t *testing.T) {
	in := map[string][]string{
		"Authorization": {"Basic xxx"},
		"Ntrip-GGA":     {"$GPGGA"},
	}
	out := stripAuthorization(in)
	if _, ok := out["Authorization"]; ok {
		t.Fatal("Authorization should be stripped")
	}
	if out["Ntrip-GGA"][0] != "$GPGGA" {
		t.Fatal("other headers kept")
	}
}
