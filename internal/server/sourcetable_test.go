package server

import (
	"strings"
	"testing"

	"github.com/gkirk/NTRIP-Accounts/internal/store"
)

func TestBuildCASLine(t *testing.T) {
	line := buildCASLine(3001, "1.1.0")
	want := "CAS;3rdParty.TrimbleTools.com;3001;JCMBsoft 3rd Party 1.1.0;JCMBsoft;1;NZL;0.0;0.0;share.ibss.trimble.com;2101;"
	if line != want {
		t.Fatalf("got %q want %q", line, want)
	}
}

func TestBuildSourcetable(t *testing.T) {
	body := buildSourcetable(3002, "1.1.0", []store.Mountpoint{
		{Mountpoint: "BASE1", STRLine: "STR;BASE1;Base One;RTCM 3;;2;GPS;;USA;40.0;-105.0;1;0;IBSS;none;B;N;500;", Password: "secret"},
	})
	if !strings.HasPrefix(strings.TrimSpace(body), "CAS;3rdParty.TrimbleTools.com;3002;") {
		t.Fatalf("missing CAS: %s", body)
	}
	if !strings.Contains(body, "JCMBsoft 3rd Party 1.1.0") {
		t.Fatalf("missing identifier version: %s", body)
	}
	if !strings.Contains(body, "STR;BASE1;") {
		t.Fatalf("missing BASE1: %s", body)
	}
	if strings.Contains(body, unmonitoredMisc) {
		t.Fatalf("monitored stream should not say not monitored: %s", body)
	}
	if !strings.HasSuffix(strings.TrimSpace(body), "ENDSOURCETABLE") {
		t.Fatalf("missing ENDSOURCETABLE: %q", body)
	}
}

func TestBuildSourcetableUnmonitoredMisc(t *testing.T) {
	body := buildSourcetable(3001, "1.2.2", []store.Mountpoint{
		{Mountpoint: "BASE1", STRLine: "STR;BASE1;Base One;RTCM 3;;2;GPS;;USA;40.0;-105.0;1;0;IBSS;none;B;N;500;orig"},
	})
	if !strings.Contains(body, ";"+unmonitoredMisc) {
		t.Fatalf("expected Misc %q in %s", unmonitoredMisc, body)
	}
	if strings.Contains(body, ";orig") {
		t.Fatalf("expected Misc overwritten: %s", body)
	}
}

func TestSetSTRMiscPadsFields(t *testing.T) {
	got := setSTRMisc("STR;MP;ID;RTCM 3", "Not monitored")
	parts := strings.Split(got, ";")
	if len(parts) < 19 {
		t.Fatalf("expected >=19 fields, got %d (%q)", len(parts), got)
	}
	if parts[18] != "Not monitored" {
		t.Fatalf("misc %q", parts[18])
	}
}

func TestBuildSourcetableEmptyMountpoints(t *testing.T) {
	body := buildSourcetable(3001, "1.1.0", nil)
	if !strings.Contains(body, "CAS;") {
		t.Fatalf("expected CAS even when empty: %q", body)
	}
	if strings.Contains(body, "STR;") {
		t.Fatalf("unexpected STR: %q", body)
	}
}

func TestIsSourcetablePath(t *testing.T) {
	if !isSourcetablePath("/") || !isSourcetablePath("") || !isSourcetablePath("/?auth=1") {
		t.Fatal("expected sourcetable paths")
	}
	if isSourcetablePath("/BASE1") {
		t.Fatal("mountpoint should not be sourcetable")
	}
}
