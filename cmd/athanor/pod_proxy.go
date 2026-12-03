package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/tcs76321/athanor/internal/gateway"
)

// startPodProxy creates a per-Core Unix-socket forward proxy. The socket is
// 0600 in a 0700 directory; only the mounted browser/forge/setup pod can reach
// it. It returns both the Core-internal path (used by the proxy listener) and
// the machine-visible path (used as a Job Pod mount source). In host-binary
// mode the two paths are the same.
func startPodProxy(ctx context.Context, stateDir, scratchHostDir, name string, proxy *gateway.Proxy) (coreSocket, hostSocket string, err error) {
	if proxy == nil {
		return "", "", fmt.Errorf("proxy is nil")
	}
	coreSocket = filepath.Join(stateDir, "scratch", "run", "proxy", name+".sock")
	hostSocket = coreSocket
	if scratchHostDir != "" {
		hostSocket = filepath.Join(scratchHostDir, "run", "proxy", name+".sock")
	}
	if err := proxy.ListenUnix(ctx, coreSocket); err != nil {
		return "", "", err
	}
	return coreSocket, hostSocket, nil
}
