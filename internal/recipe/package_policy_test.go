package recipe

import (
	"context"
	"net"
	"testing"

	"github.com/tcs76321/athanor/internal/gateway"
)

type publicResolver struct{}

func (publicResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
}

func TestPackageProxyPolicy(t *testing.T) {
	p, err := NewPackageProxyPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := publicResolver{}
	for _, u := range []string{
		"https://pypi.org/simple/",
		"https://registry.npmjs.org/pkg",
		"https://api.nuget.org/v3/index.json",
		"https://deb.debian.org/debian/",
	} {
		if res, err := p.Eval(context.Background(), u, r); err != nil || res.Decision != gateway.DecisionAllowed {
			t.Errorf("%s denied: %v %v", u, res, err)
		}
	}
	if res, _ := p.Eval(context.Background(), "https://evil.example.com/pkg", r); res.Decision == gateway.DecisionAllowed {
		t.Fatal("an unofficial host was allowed")
	}
}

func TestPackageProxyPolicyExtraHosts(t *testing.T) {
	p, err := NewPackageProxyPolicy([]string{"packages.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Eval(context.Background(), "https://packages.example.org/x", publicResolver{})
	if err != nil || res.Decision != gateway.DecisionAllowed {
		t.Fatalf("extra host denied: %v %v", res, err)
	}
}
