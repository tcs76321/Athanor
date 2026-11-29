package gateway

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tcs76321/athanor/internal/store"
)

type proxyEvents struct{ events []store.Event }

func (p *proxyEvents) AppendEvent(ctx context.Context, e store.Event) (int64, error) {
	p.events = append(p.events, e)
	return int64(len(p.events)), nil
}

func testProxy(t *testing.T, events EventLogger) (*Proxy, *httptest.Server) {
	t.Helper()
	policy, err := NewPolicyWithOptions(PolicyOptions{
		DefaultPolicy: "deny", AllowList: []string{"127.0.0.1"},
		InsecureSkipPrivateIPGuard: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := NewProxy(ProxyOptions{Policy: policy, Resolver: &NetworkResolver{}, Events: events})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(proxy)
	t.Cleanup(ts.Close)
	return proxy, ts
}

func proxyClient(t *testing.T, proxyURL *url.URL, tlsSkip bool) *http.Client {
	t.Helper()
	tr := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	if tlsSkip {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // test-only upstream
	}
	return &http.Client{Transport: tr}
}

func TestProxyHTTP(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxied")
	}))
	defer upstream.Close()
	events := &proxyEvents{}
	_, proxyServer := testProxy(t, events)
	proxyURL, _ := url.Parse(proxyServer.URL)
	client := proxyClient(t, proxyURL, false)
	resp, err := client.Get(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "proxied" {
		t.Fatalf("status=%d body=%q", resp.StatusCode, body)
	}
	if len(events.events) != 1 || events.events[0].Data["event"] != "proxy_allowed" {
		t.Fatalf("events = %+v", events.events)
	}
}

func TestProxyDeniesOffList(t *testing.T) {
	events := &proxyEvents{}
	_, proxyServer := testProxy(t, events)
	proxyURL, _ := url.Parse(proxyServer.URL)
	client := proxyClient(t, proxyURL, false)
	resp, err := client.Get("http://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if len(events.events) == 0 || events.events[0].Data["event"] != "proxy_denied" {
		t.Fatalf("events = %+v", events.events)
	}
}

func TestProxyConnectTLS(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "tls-proxied")
	}))
	defer upstream.Close()
	_, proxyServer := testProxy(t, nil)
	proxyURL, _ := url.Parse(proxyServer.URL)
	client := proxyClient(t, proxyURL, true)
	resp, err := client.Get(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "tls-proxied") {
		t.Fatalf("status=%d body=%q", resp.StatusCode, body)
	}
}
