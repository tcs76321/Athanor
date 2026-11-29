package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/tcs76321/athanor/internal/gateway"
)

// startPodProxy creates a per-Core Unix-socket forward proxy. The socket is
// 0600 in a 0700 directory; only the mounted browser/forge pod can reach it.
// The proxy itself enforces the gateway policy and pins resolved IPs.
func startPodProxy(ctx context.Context, stateDir, name string, proxy *gateway.Proxy) (string, error) {
	if proxy == nil {
		return "", fmt.Errorf("proxy is nil")
	}
	socket := filepath.Join(stateDir, "run", "proxy", name+".sock")
	if err := proxy.ListenUnix(ctx, socket); err != nil {
		return "", err
	}
	return socket, nil
}
