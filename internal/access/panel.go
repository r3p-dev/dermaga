package access

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// CheckPanelDomain is the installer's DNS check (INST-13): the A record must be one of the server's
// IPv4 addresses (or, on an IPv6-only server, the AAAA record one of its IPv6 addresses), and any
// AAAA record must point here too, since Let's Encrypt prefers IPv6. On failure the message names the
// exact record to create, change or remove.
func CheckPanelDomain(ctx context.Context, domain string, addrs []string, lookup DNSLookup) (bool, string) {
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIP
	}
	d := strings.ToLower(strings.TrimSpace(domain))
	var v4, v6 []string
	for _, a := range addrs {
		if ip, err := netip.ParseAddr(a); err == nil {
			if ip.Unmap().Is4() {
				v4 = append(v4, ip.Unmap().String())
			} else {
				v6 = append(v6, ip.String())
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	records := func(network string) []string {
		ips, _ := lookup(ctx, network, d)
		var out []string
		for _, ip := range ips {
			if a, ok := netip.AddrFromSlice(ip); ok {
				out = append(out, a.Unmap().String())
			}
		}
		return out
	}
	a, aaaa := records("ip4"), records("ip6")
	again := "Then run the same command again (DNS changes can take a few minutes)."

	if len(v4) == 0 { // IPv6-only server
		if len(v6) == 0 {
			return false, "This server has no address to compare the DNS records with."
		}
		if len(aaaa) == 0 || !allIn(aaaa, v6) {
			return false, fmt.Sprintf("The AAAA record of %s must point to this server. Create or change it:\n  AAAA  %s  ->  %s\n%s", d, d, v6[0], again)
		}
		return true, ""
	}
	switch {
	case len(a) == 0:
		return false, fmt.Sprintf("There is no A record for %s yet. Create this DNS record:\n  A  %s  ->  %s\n%s", d, d, v4[0], again)
	case !allIn(a, v4):
		return false, fmt.Sprintf("The A record of %s points to %s, not to this server (%s). Change it to:\n  A  %s  ->  %s\n%s",
			d, strings.Join(a, ", "), v4[0], d, v4[0], again)
	case len(aaaa) > 0 && !allIn(aaaa, v6):
		fix := "Remove the AAAA record"
		if len(v6) > 0 {
			fix = fmt.Sprintf("Remove the AAAA record, or change it to:\n  AAAA  %s  ->  %s\n", d, v6[0])
		} else {
			fix += ".\n"
		}
		return false, fmt.Sprintf("The AAAA record of %s points to %s, which is not this server; Let's Encrypt would try it and fail. %s%s",
			d, strings.Join(aaaa, ", "), fix, again)
	}
	return true, ""
}

func allIn(records, addrs []string) bool {
	for _, r := range records {
		if !slices.Contains(addrs, r) {
			return false
		}
	}
	return true
}
