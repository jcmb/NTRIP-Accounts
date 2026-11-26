package server

import "testing"

func TestResolveListenAddr(t *testing.T) {
	network, addr := resolveListenAddr(":3001")
	if network != "tcp4" || addr != "0.0.0.0:3001" {
		t.Fatalf("empty host: got %s %s", network, addr)
	}
	network, addr = resolveListenAddr("0.0.0.0:3001")
	if network != "tcp4" || addr != "0.0.0.0:3001" {
		t.Fatalf("0.0.0.0: got %s %s", network, addr)
	}
	network, addr = resolveListenAddr("127.0.0.1:3001")
	if network != "tcp4" || addr != "127.0.0.1:3001" {
		t.Fatalf("127.0.0.1: got %s %s", network, addr)
	}
	network, addr = resolveListenAddr("[::]:3001")
	if network != "tcp" || addr != "[::]:3001" {
		t.Fatalf("[::]: got %s %s", network, addr)
	}
}
