// SPDX-FileCopyrightText: © 2026 OpenCHAMI a Series of LF Projects, LLC
//
// SPDX-License-Identifier: MIT

package coresmd

import (
	"net"
	"testing"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/dhcpv6"

	"github.com/openchami/coresmd/internal/cache"
	"github.com/openchami/coresmd/internal/smdclient"
)

func TestParseConfig_DropUnknown(t *testing.T) {
	for _, tt := range []struct {
		args     []string
		want     bool
		wantErrs int
	}{
		{nil, false, 0},
		{[]string{"drop_unknown=true"}, true, 0},
		{[]string{"drop_unknown=false"}, false, 0},
		{[]string{"drop_unknown=maybe"}, false, 1},
	} {
		cfg, errs := parseConfig(tt.args...)
		if cfg.dropUnknown != tt.want || len(errs) != tt.wantErrs {
			t.Errorf("parseConfig(%q): dropUnknown=%v errs=%v", tt.args, cfg.dropUnknown, errs)
		}
	}
}

func TestHandlers_UnknownMAC(t *testing.T) {
	// The handlers use package globals; restore them and keep these cases sequential.
	oldConfig, oldCache := globalConfig, smdCache
	t.Cleanup(func() { globalConfig, smdCache = oldConfig, oldCache })
	smdCache = &cache.Cache{
		EthernetInterfaces: map[string]smdclient.EthernetInterface{},
		Components:         map[string]smdclient.Component{},
	}
	hw := net.HardwareAddr{0x02, 0, 0, 0, 0, 0x01}

	req4, err := dhcpv4.NewDiscovery(hw)
	if err != nil {
		t.Fatal(err)
	}
	req6, err := dhcpv6.NewSolicit(hw)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name string
		args []string
		drop bool
	}{
		{"default passes to next plugin", nil, false},
		{"drop_unknown", []string{"drop_unknown=true"}, true},
		{"subnet lookup default", []string{"rule=subnet:192.0.2.0/24,cidr:24"}, false},
		{"subnet lookup drop_unknown", []string{"rule=subnet:192.0.2.0/24,cidr:24", "drop_unknown=true"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, errs := parseConfig(tt.args...)
			if len(errs) != 0 {
				t.Fatal(errs)
			}
			globalConfig = cfg

			resp4, err := dhcpv4.NewReplyFromRequest(req4, dhcpv4.WithMessageType(dhcpv4.MessageTypeOffer))
			if err != nil {
				t.Fatal(err)
			}
			if got, stop := Handler4(req4, resp4); (got == nil) != tt.drop || stop != tt.drop {
				t.Errorf("Handler4: response=%v stop=%v, want drop=%v", got, stop, tt.drop)
			}

			resp6, err := dhcpv6.NewAdvertiseFromSolicit(req6)
			if err != nil {
				t.Fatal(err)
			}
			if got, stop := Handler6(req6, resp6); (got == nil) != tt.drop || stop != tt.drop {
				t.Errorf("Handler6: response=%v stop=%v, want drop=%v", got, stop, tt.drop)
			}
		})
	}
}
