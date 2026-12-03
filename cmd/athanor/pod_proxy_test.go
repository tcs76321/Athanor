package main

import (
	"context"
	"os"
	"testing"

	"github.com/tcs76321/athanor/internal/gateway"
)

func TestStartPodProxyCreatesPrivateSocket(t *testing.T) {
	policy, err := gateway.NewPolicyWithOptions(gateway.PolicyOptions{
		DefaultPolicy: "deny", AllowList: []string{"example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := gateway.NewProxy(gateway.ProxyOptions{
		Policy: policy, Resolver: &gateway.NetworkResolver{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "apx")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	socket, hostSocket, err := startPodProxy(ctx, dir, "", "network", proxy)
	if err != nil {
		t.Fatal(err)
	}
	if hostSocket != socket {
		t.Fatalf("host socket = %q, want %q in host mode", hostSocket, socket)
	}
	info, err := os.Stat(socket)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %o, want 600", info.Mode().Perm())
	}
	if info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("not a socket: %v", info.Mode())
	}
}
