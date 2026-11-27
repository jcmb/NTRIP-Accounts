package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMagicLinkAndMembers(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	token, _, err := st.CreateLoginToken(ctx, "Alice@Example.COM")
	if err != nil {
		t.Fatal(err)
	}
	email, err := st.ConsumeLoginToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if email != "alice@example.com" {
		t.Fatalf("email %q", email)
	}
	if _, err := st.ConsumeLoginToken(ctx, token); err == nil {
		t.Fatal("expected token reuse to fail")
	}

	sid, _, err := st.CreateSession(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.SessionEmail(ctx, sid)
	if err != nil || got != email {
		t.Fatalf("session %q err=%v", got, err)
	}

	acct, err := st.CreateAccountWithOwner(ctx, "Acme", email, 3001, 9999, 3000)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := st.IsAccountMember(ctx, acct.ID, email)
	if err != nil || !ok {
		t.Fatal("owner should be member")
	}
	if err := st.AddAccountMember(ctx, acct.ID, "bob@example.com"); err != nil {
		t.Fatal(err)
	}
	members, err := st.ListAccountMembers(ctx, acct.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("members=%v err=%v", members, err)
	}
	if err := st.RemoveAccountMember(ctx, acct.ID, email); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveAccountMember(ctx, acct.ID, "bob@example.com"); err == nil {
		t.Fatal("expected cannot remove last user")
	}

	list, err := st.ListAccountsForEmail(ctx, "bob@example.com")
	if err != nil || len(list) != 1 {
		t.Fatalf("bob accounts=%v err=%v", list, err)
	}
}

func TestBootstrapOrphans(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "boot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	acct, err := st.CreateAccount(ctx, "orphan", 3001, 9999, 3000)
	if err != nil {
		t.Fatal(err)
	}
	n, err := st.BootstrapOrphanAccounts(ctx, "admin@example.com")
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	ok, _ := st.IsAccountMember(ctx, acct.ID, "admin@example.com")
	if !ok {
		t.Fatal("expected bootstrap member")
	}
	n, err = st.BootstrapOrphanAccounts(ctx, "admin@example.com")
	if err != nil || n != 0 {
		t.Fatalf("second bootstrap n=%d err=%v", n, err)
	}
}
