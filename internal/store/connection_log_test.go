package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestConnectionLog(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "clog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	acct, err := st.CreateAccount(ctx, "clog-demo", 3001, 9999, 3000)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendConnectionLog(ctx, acct.ID, "1.2.3.4:55", "sourcetable", "", "/", "", false, "local 0"); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendConnectionLog(ctx, acct.ID, "1.2.3.4:56", "stream", "MP1", "/MP1", "org", true, "passthrough"); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListConnectionLog(ctx, acct.ID, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%v err=%v", list, err)
	}
	if list[0].Event != "stream" || list[0].Username != "org" {
		t.Fatalf("newest entry: %+v", list[0])
	}
}
