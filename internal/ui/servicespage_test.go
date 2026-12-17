package ui

import (
	"net/netip"
	"testing"

	"deedles.dev/trayscale/internal/tsutil"
	"tailscale.com/tailcfg"
)

func TestServiceEntries(t *testing.T) {
	vip := netip.MustParseAddr("100.116.61.178")
	host := (&tailcfg.Node{
		StableID:      "host",
		Name:          "think-pad.example.ts.net.",
		PrimaryRoutes: []netip.Prefix{netip.PrefixFrom(vip, 32)},
	}).View()
	other := (&tailcfg.Node{StableID: "other", Name: "other.example.ts.net."}).View()
	status := &tsutil.IPNStatus{Peers: map[tailcfg.StableNodeID]tailcfg.NodeView{
		"host":  host,
		"other": other,
	}}

	services := map[tailcfg.ServiceName]tailcfg.ServiceDetails{
		"svc:wiki": {
			Name:  "svc:wiki",
			Addrs: []netip.Addr{vip},
			Ports: []tailcfg.ProtoPortRange{{Proto: 6, Ports: tailcfg.PortRange{First: 443, Last: 443}}},
		},
		"svc:db": {
			Name:        "svc:db",
			DisplayName: "Database",
			Ports:       []tailcfg.ProtoPortRange{{Proto: 6, Ports: tailcfg.PortRange{First: 5432, Last: 5432}}},
		},
	}

	got := serviceEntries(services, status)
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(got), got)
	}

	db, wiki := got[0], got[1]
	if db.title != "Database" || db.url != "" || db.via != "" {
		t.Errorf("db entry = %+v", db)
	}
	if wiki.title != "wiki" || wiki.url != "https://wiki" || wiki.via != peerName(host) {
		t.Errorf("wiki entry = %+v", wiki)
	}
}

func TestPortIn(t *testing.T) {
	r := tailcfg.PortRange{First: 80, Last: 443}
	for port, want := range map[uint16]bool{79: false, 80: true, 443: true, 444: false} {
		if got := portIn(r, port); got != want {
			t.Errorf("portIn(%v, %d) = %v, want %v", r, port, got, want)
		}
	}
}
