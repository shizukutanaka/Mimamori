package main

import (
	"net/netip"
	"testing"

	"github.com/shizukutanaka/Mimamori/internal/ssdp"
)

func TestPortForwardFindingsPortRange(t *testing.T) {
	client := netip.MustParseAddr("192.168.1.30")
	names := map[netip.Addr]string{client: "Home hub"}
	mapping := func(externalPort, internalPort int) []ssdp.PortMapping {
		return []ssdp.PortMapping{{
			ExternalPort: externalPort, Protocol: "TCP", InternalPort: internalPort,
			InternalClient: client.String(), Enabled: true,
		}}
	}

	// A port outside 1-65535 cannot forward anything, so an entry the
	// router reports with one describes no real exposure and must not
	// become a finding.
	for _, test := range []struct {
		name         string
		externalPort int
		internalPort int
	}{
		{"external port zero", 0, 8080},
		{"external port negative", -1, 8080},
		{"external port above range", 65536, 8080},
		{"external port far above range", 70000, 8080},
		{"internal port zero", 8080, 0},
		{"internal port negative", 8080, -22},
		{"internal port above range", 8080, 65536},
	} {
		t.Run(test.name, func(t *testing.T) {
			findings := makeFindings(nil, nil, netip.Addr{}, nil, names, nil, mapping(test.externalPort, test.internalPort), "en")
			if len(findings) != 0 {
				t.Fatalf("makeFindings() returned %d findings, want 0: %#v", len(findings), findings)
			}
		})
	}

	// The boundary ports themselves are real and keep being reported.
	for _, test := range []struct {
		name         string
		externalPort int
		internalPort int
	}{
		{"lowest ports", 1, 1},
		{"highest ports", 65535, 65535},
	} {
		t.Run(test.name, func(t *testing.T) {
			findings := makeFindings(nil, nil, netip.Addr{}, nil, names, nil, mapping(test.externalPort, test.internalPort), "en")
			if len(findings) != 1 {
				t.Fatalf("makeFindings() returned %d findings, want 1: %#v", len(findings), findings)
			}
			if findings[0].Port != test.externalPort {
				t.Fatalf("finding port = %d, want %d", findings[0].Port, test.externalPort)
			}
		})
	}
}
