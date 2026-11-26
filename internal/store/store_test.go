package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestAccountAndMountpoints(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	acct, err := st.CreateAccount(ctx, "demo", 3001, 3000)
	if err != nil {
		t.Fatal(err)
	}
	if acct.Port != 3001 {
		t.Fatalf("first port want 3001 got %d", acct.Port)
	}

	now := time.Now().UTC()
	err = st.UpsertMountpoints(ctx, acct.ID, []Mountpoint{
		{Mountpoint: "A", STRLine: "STR;A;...;CMRx;", Up: true, Username: "u1", Password: "p1", LastCheckedAt: now, HasLastCheck: true},
		{Mountpoint: "B", STRLine: "STR;B;...;RTCM 3;", Up: true, Username: "u2", Password: "p2", LastCheckedAt: now, HasLastCheck: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	ups, err := st.ListUpMountpoints(ctx, acct.ID)
	if err != nil || len(ups) != 2 {
		t.Fatalf("up=%v err=%v", ups, err)
	}
	if ups[0].Username == "" {
		t.Fatal("expected username on stream")
	}

	if err := st.SetMountpointStatus(ctx, ups[0].ID, false, now); err != nil {
		t.Fatal(err)
	}
	ups, err = st.ListUpMountpoints(ctx, acct.ID)
	if err != nil || len(ups) != 1 {
		t.Fatalf("expected 1 up, got %d", len(ups))
	}

	all, err := st.ListMountpoints(ctx, acct.ID)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 total, got %d", len(all))
	}
	var checked bool
	for _, m := range all {
		if m.HasLastCheck {
			checked = true
		}
	}
	if !checked {
		t.Fatal("expected last check time")
	}

	if err := st.DeleteMountpoint(ctx, acct.ID, all[0].ID); err != nil {
		t.Fatal(err)
	}
	all, _ = st.ListMountpoints(ctx, acct.ID)
	if len(all) != 1 {
		t.Fatalf("expected 1 after delete, got %d", len(all))
	}

	// Second credential set adds without wiping the first.
	err = st.UpsertMountpoints(ctx, acct.ID, []Mountpoint{
		{Mountpoint: "C", STRLine: "STR;C;...;RTCM 3;", Up: true, Username: "u3", Password: "p3", LastCheckedAt: now, HasLastCheck: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	all, _ = st.ListMountpoints(ctx, acct.ID)
	if len(all) != 2 {
		t.Fatalf("expected 2 after second import, got %d", len(all))
	}
}
