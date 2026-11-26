package admin

import "testing"

func TestStrFormatAndCMRx(t *testing.T) {
	line := "STR;BASE1;Base One;CMRx;;2;GPS;;USA;40.0;-105.0;1;0;IBSS;none;B;N;500;"
	if got := strServerName(line); got != "Base One" {
		t.Fatalf("server name %q", got)
	}
	if got := strFormat(line); got != "CMRx" {
		t.Fatalf("format %q", got)
	}
	if !isCMRxFormat("CMRx") || !isCMRxFormat("cmrx") {
		t.Fatal("expected CMRx match")
	}
	if isCMRxFormat("RTCM 3") {
		t.Fatal("RTCM 3 should not be CMRx")
	}
}
