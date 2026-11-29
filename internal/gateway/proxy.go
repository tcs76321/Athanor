package gateway

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tcs76321/athanor/internal/store"
)

// ProxyOptions configures the forward proxy used by isolated pods whose only
// egress is a Unix socket. The proxy applies the same Policy and Resolver as
// the fetch client: allowlist, deny list, private-IP guard, and audit.
type ProxyOptions struct {
	Policy   *Policy
	Resolver Resolver
	Events   EventLogger
	Logger   *slog.Logger
	// MaxBytes bounds one proxied response/stream. 0 uses 64 MiB.
	MaxBytes int64
	// Timeout bounds one dial. 0 uses 30s.
	Timeout time.Duration
}

// Proxy is a forward HTTP proxy (absolute-form requests plus CONNECT). It is
// deliberately not a caching proxy and not a TLS-intercepting MITM: HTTPS is a
// pinned-IP tunnel, and the caller's TLS session remains end-to-end.
type Proxy struct {
	policy   *Policy
	resolver Resolver
	events   EventLogger
	logger   *slog.Logger
	maxBytes int64
	timeout  time.Duration
}

// NewProxy returns a proxy. Policy and Resolver are required.
func NewProxy(o ProxyOptions) (*Proxy, error) {
	if o.Policy == nil {
		return nil, errors.New("gateway: proxy requires a policy")
	}
	if o.Resolver == nil {
		return nil, errors.New("gateway: proxy requires a resolver")
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = 64 << 20
	}
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Proxy{policy: o.Policy, resolver: o.Resolver, events: o.Events,
		logger: o.Logger, maxBytes: o.MaxBytes, timeout: o.Timeout}, nil
}

// ServeHTTP handles one proxy request.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	p.handleHTTP(w, r)
}

func (p *Proxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if !r.URL.IsAbs() {
		http.Error(w, "proxy requires an absolute URL", http.StatusBadRequest)
		return
	}
	target := r.URL.String()
	eval, err := p.policy.Eval(r.Context(), target, p.resolver)
	if err != nil || eval.Decision != DecisionAllowed {
		p.audit(r.Context(), "proxy_denied", target, eval.Reason, 0)
		http.Error(w, "proxy policy denied the request: "+eval.Reason, http.StatusForbidden)
		return
	}
	port := r.URL.Port()
	if port == "" {
		port = "80"
	}
	conn, err := p.dialPinned(r.Context(), eval.ResolvedIPs, port)
	if err != nil {
		p.audit(r.Context(), "proxy_error", target, "dial", 0)
		http.Error(w, "proxy dial failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = conn.Close() }()

	out := r.Clone(r.Context())
	out.RequestURI = ""
	stripHopHeaders(out.Header)
	if err := out.WriteProxy(conn); err != nil {
		p.audit(r.Context(), "proxy_error", target, "write", 0)
		http.Error(w, "proxy write failed", http.StatusBadGateway)
		return
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), out)
	if err != nil {
		p.audit(r.Context(), "proxy_error", target, "read", 0)
		http.Error(w, "proxy read failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	stripHopHeaders(resp.Header)
	for k, vals := range resp.Header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	n, _ := io.Copy(w, io.LimitReader(resp.Body, p.maxBytes))
	p.audit(r.Context(), "proxy_allowed", target, "allowed", n)
}

func (p *Proxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, "443"
	}
	target := "https://" + host + "/"
	eval, err := p.policy.Eval(r.Context(), target, p.resolver)
	if err != nil || eval.Decision != DecisionAllowed {
		p.audit(r.Context(), "proxy_denied", target, eval.Reason, 0)
		http.Error(w, "proxy policy denied the request: "+eval.Reason, http.StatusForbidden)
		return
	}
	conn, err := p.dialPinned(r.Context(), eval.ResolvedIPs, port)
	if err != nil {
		p.audit(r.Context(), "proxy_error", target, "dial", 0)
		http.Error(w, "proxy dial failed", http.StatusBadGateway)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		_ = conn.Close()
		http.Error(w, "proxy does not support CONNECT", http.StatusInternalServerError)
		return
	}
	client, _, err := hijacker.Hijack()
	if err != nil {
		_ = conn.Close()
		return
	}
	_, _ = client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	p.audit(r.Context(), "proxy_connect", target, "allowed", 0)
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(conn, client); done <- struct{}{} }()
	go func() { _, _ = io.Copy(client, conn); done <- struct{}{} }()
	<-done
	<-done
	_ = client.Close()
	_ = conn.Close()
}

func (p *Proxy) dialPinned(ctx context.Context, ips []net.IP, port string) (net.Conn, error) {
	if len(ips) == 0 {
		return nil, errors.New("policy returned no resolved IP")
	}
	d := &net.Dialer{Timeout: p.timeout}
	var last error
	for _, ip := range ips {
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

func stripHopHeaders(h http.Header) {
	for _, name := range []string{
		"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
	} {
		h.Del(name)
	}
}

func (p *Proxy) audit(ctx context.Context, event, target, reason string, bytes int64) {
	if p.events == nil {
		return
	}
	host := ""
	if u, err := url.Parse(target); err == nil {
		host = u.Hostname()
	}
	_, err := p.events.AppendEvent(ctx, store.Event{
		Category: "network",
		Data: map[string]any{
			"event": event, "url": target, "host": host,
			"decision": reason, "bytes": bytes,
		},
	})
	if err != nil {
		p.logger.Warn("gateway proxy: audit", "event", event, "err", err)
	}
}

// ListenUnix creates a private Unix-socket listener (0700 directory, 0600
// socket), serves the proxy on it, and removes the socket when ctx ends. The
// Core never constructs a raw listener itself; Gate G1 requires socket
// creation to stay inside the gateway package.
func (p *Proxy) ListenUnix(ctx context.Context, socket string) error {
	if strings.TrimSpace(socket) == "" {
		return errors.New("gateway proxy: empty socket path")
	}
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("gateway proxy: create socket dir: %w", err)
	}
	_ = os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return fmt.Errorf("gateway proxy: listen %s: %w", socket, err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		_ = ln.Close()
		return fmt.Errorf("gateway proxy: secure socket: %w", err)
	}
	go func() {
		defer func() { _ = os.Remove(socket) }()
		_ = p.Serve(ctx, ln)
	}()
	return nil
}

// Serve runs the proxy on a caller-owned listener (normally a Unix socket) and
// shuts down when ctx is canceled.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{Handler: p}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("gateway proxy: %w", err)
	}
	return nil
}

// CheckProxyTarget is a small helper for tests and adapters that need the
// policy decision without opening a connection.
func (p *Proxy) CheckProxyTarget(ctx context.Context, raw string) EvalResult {
	eval, _ := p.policy.Eval(ctx, raw, p.resolver)
	return eval
}
