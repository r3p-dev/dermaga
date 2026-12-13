package access_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"dermaga/internal/access"
)

func lookupOf(a, aaaa []string) access.DNSLookup {
	return func(_ context.Context, network, _ string) ([]net.IP, error) {
		recs := a
		if network == "ip6" {
			recs = aaaa
		}
		if len(recs) == 0 {
			return nil, errors.New("no such host")
		}
		var ips []net.IP
		for _, r := range recs {
			ips = append(ips, net.ParseIP(r))
		}
		return ips, nil
	}
}

// INST-13: the A record must point here; an AAAA record, if one exists, must point here too.
func TestCheckPanelDomain_INST13(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		addrs   []string
		a, aaaa []string
		ok      bool
		want    []string // in the message
	}{
		{"A matches", []string{"203.0.113.10"}, []string{"203.0.113.10"}, nil, true, nil},
		{"A and AAAA match", []string{"203.0.113.10", "2001:db8::10"}, []string{"203.0.113.10"}, []string{"2001:db8::10"}, true, nil},
		{"no A record", []string{"203.0.113.10"}, nil, nil, false, []string{"A", "panel.example.com", "203.0.113.10", "no A record"}},
		{"A elsewhere", []string{"203.0.113.10"}, []string{"198.51.100.1"}, nil, false, []string{"198.51.100.1", "203.0.113.10"}},
		{"AAAA elsewhere", []string{"203.0.113.10"}, []string{"203.0.113.10"}, []string{"2001:db8::99"}, false, []string{"AAAA", "2001:db8::99", "Let's Encrypt"}},
		{"AAAA, server has other v6", []string{"203.0.113.10", "2001:db8::10"}, []string{"203.0.113.10"}, []string{"2001:db8::99"}, false, []string{"2001:db8::10"}},
		{"IPv6-only server", []string{"2001:db8::10"}, nil, []string{"2001:db8::10"}, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, msg := access.CheckPanelDomain(ctx, "Panel.Example.com", tc.addrs, lookupOf(tc.a, tc.aaaa))
			if ok != tc.ok {
				t.Fatalf("ok=%v want %v (%s)", ok, tc.ok, msg)
			}
			for _, w := range tc.want {
				if !strings.Contains(msg, w) {
					t.Fatalf("message %q lacks %q", msg, w)
				}
			}
		})
	}
}

// LAP-1 with a panel domain: the panel address first, the tunnel as the way in when it is down.
func TestLaptopCommandNamesPanelDomain_LAP1(t *testing.T) {
	tg := access.Target{Address: "203.0.113.10", Port: 4222, ServerHostname: "vps1", PanelDomain: "panel.example.com"}
	cmd, err := access.LaptopCommand(tg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd, "Saved. From now on: ssh $a for a shell. The panel is at https://panel.example.com; if it is ever unreachable, ssh $a and open http://localhost:7070") {
		t.Fatalf("command:\n%s", cmd)
	}
	tg.PanelDomain = "evil.example.com; rm -rf ~"
	if _, err := access.LaptopCommand(tg); err == nil {
		t.Fatal("unsafe panel domain accepted")
	}
}
