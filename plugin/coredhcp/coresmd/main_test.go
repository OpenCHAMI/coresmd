// SPDX-FileCopyrightText: © 2024-2025 Triad National Security, LLC.
// SPDX-FileCopyrightText: © 2026 OpenCHAMI a Series of LF Projects, LLC
//
// SPDX-License-Identifier: MIT

package coresmd

import (
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/dhcpv6"
	"github.com/insomniacslk/dhcp/iana"

	"github.com/openchami/coresmd/internal/cache"
	"github.com/openchami/coresmd/internal/rule"
	"github.com/openchami/coresmd/internal/smdclient"
	"github.com/openchami/coresmd/internal/tftp"
)

func TestConfigString_IncludesKeyFields(t *testing.T) {
	svc, _ := url.Parse("https://svc.example.test")
	ipxe, _ := url.Parse("https://ipxe.example.test")
	tftpURI, _ := url.Parse("tftp://[fd00::1]:69")
	cacheDur := 10 * time.Second
	leaseDur := 5 * time.Minute

	cfg := Config{
		svcBaseURI:     svc,
		ipxeURI:        ipxe,
		ipxeBootloader: "snponly-x86_64.efi",
		tftpURI:        tftpURI,
		caCert:         "/etc/ssl/ca.pem",
		cacheValid:     &cacheDur,
		leaseTime:      &leaseDur,
		singlePort:     true,
		tftpDir:        "/tftp",
		tftpPort:       1069,
		domain:         "example.test",
		ruleLog:        "debug",
	}

	s := cfg.String()
	wantSubstrings := []string{
		"svc_base_uri=" + svc.String(),
		"ipxe_uri=" + ipxe.String(),
		"ipxe_bootloader=snponly-x86_64.efi",
		"tftp_uri=" + tftpURI.String(),
		"ca_cert=/etc/ssl/ca.pem",
		"cache_valid=" + cacheDur.String(),
		"lease_time=" + leaseDur.String(),
		"single_port=true",
		"tftp_dir=/tftp",
		"tftp_port=1069",
		"domain=example.test",
		"rule_log=debug",
	}
	for _, sub := range wantSubstrings {
		if !strings.Contains(s, sub) {
			t.Fatalf("Config.String() missing %q in %q", sub, s)
		}
	}
}

func TestConfigValidateTFTPURI(t *testing.T) {
	tests := []struct {
		name string
		uri  string
		want string
	}{
		{name: "missing"},
		{name: "wrong_scheme", uri: "http://[fd00::1]:69", want: "must be an absolute tftp URI"},
		{name: "missing_host", uri: "tftp:/ipxe", want: "must be an absolute tftp URI"},
		{name: "query", uri: "tftp://[fd00::1]:69?file=ipxe.efi", want: "must not include a query"},
		{name: "valid", uri: "tftp://[fd00::1]:69/ipxe", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{}
			if tt.uri != "" {
				var err error
				cfg.tftpURI, err = url.Parse(tt.uri)
				if err != nil {
					t.Fatalf("url.Parse(%q): %v", tt.uri, err)
				}
			}
			errs := cfg.validateTFTPURI()
			if tt.want == "" {
				if len(errs) != 0 {
					t.Fatalf("validateTFTPURI() errors=%v", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), tt.want) {
				t.Fatalf("validateTFTPURI() errors=%v, want %q", errs, tt.want)
			}
		})
	}
}

func TestParseConfig_Rules(t *testing.T) {
	cacheDur := 15 * time.Second
	leaseDur := 30 * time.Minute

	args := []string{
		"svc_base_uri=https://svc.example.test",
		"ipxe_uri=https://ipxe.example.test/bootscript",
		"ca_cert=/etc/pki/ca.pem",
		"cache_valid=" + cacheDur.String(),
		"lease_time=" + leaseDur.String(),
		"single_port=true",
		"tftp_dir=/tftp",
		"tftp_port=1069",
		"domain=cluster.local",
		"rule_log=info",
		"rule=name:special,type:Node,id:x1000s0c0b0n0,hostname:login-{id},domain:mgmt.local",
	}

	cfg, errs := parseConfig(args...)
	if len(errs) != 0 {
		t.Fatalf("parseConfig() unexpected errors: %v", errs)
	}
	if cfg.ruleLog != "info" {
		t.Fatalf("ruleLog=%q", cfg.ruleLog)
	}
	if len(cfg.rules) != 1 {
		t.Fatalf("rules len=%d, want 1", len(cfg.rules))
	}
	found := false
	for _, r := range cfg.rules {
		if r.Name == "special" {
			found = true
			// Rule-level log is omitted; it should inherit from global rule_log.
			if r.Log != "" {
				t.Fatalf("expected rule.Log to be empty before validate, got %q", r.Log)
			}
			if r.Match.ID != "x1000s0c0b0n0" {
				t.Fatalf("special rule id=%q", r.Match.ID)
			}
			if r.Match.Types == nil || !r.Match.Types["Node"] {
				t.Fatalf("special rule type match missing")
			}
			if r.Action.Hostname != "login-{id}" {
				t.Fatalf("special rule hostname=%q", r.Action.Hostname)
			}
			if r.Action.Domain != "mgmt.local" {
				t.Fatalf("special rule domain=%q", r.Action.Domain)
			}
		}
	}
	if !found {
		t.Fatalf("did not find explicit rule named 'special'")
	}
}

func TestParseConfig_IPXEURI(t *testing.T) {
	cfg, errs := parseConfig(
		"svc_base_uri=https://svc.example.test",
		"ipxe_uri=https://ipxe.example.test/bootscript",
	)
	if len(errs) != 0 {
		t.Fatalf("parseConfig() unexpected errors: %v", errs)
	}
	if cfg.ipxeURI == nil {
		t.Fatal("ipxeURI is nil")
	}
	if got, want := cfg.ipxeURI.String(), "https://ipxe.example.test/bootscript"; got != want {
		t.Fatalf("ipxeURI=%q, want %q", got, want)
	}
}

func TestParseConfig_TFTPURI(t *testing.T) {
	cfg, errs := parseConfig(
		"svc_base_uri=https://svc.example.test",
		"ipxe_uri=https://ipxe.example.test/bootscript",
		"tftp_uri=tftp://[fd00::1]:69/ipxe",
	)
	if len(errs) != 0 {
		t.Fatalf("parseConfig() unexpected errors: %v", errs)
	}
	if cfg.tftpURI == nil {
		t.Fatal("tftpURI is nil")
	}
	if got, want := cfg.tftpURI.String(), "tftp://[fd00::1]:69/ipxe"; got != want {
		t.Fatalf("tftpURI=%q, want %q", got, want)
	}
}

func TestParseConfig_IPXEBootloader(t *testing.T) {
	cfg, errs := parseConfig(
		"svc_base_uri=https://svc.example.test",
		"ipxe_uri=https://ipxe.example.test/bootscript",
		"ipxe_bootloader=snponly-x86_64.efi",
	)
	if len(errs) != 0 {
		t.Fatalf("parseConfig() unexpected errors: %v", errs)
	}
	if got, want := cfg.ipxeBootloader, "snponly-x86_64.efi"; got != want {
		t.Fatalf("ipxeBootloader=%q, want %q", got, want)
	}
}

func TestConfigValidate_IPXEBootloader(t *testing.T) {
	svc, _ := url.Parse("https://svc.example.test")
	ipxeURI, _ := url.Parse("https://ipxe.example.test/bootscript")
	tests := []struct {
		name       string
		bootloader string
		wantErr    bool
	}{
		{name: "empty uses architecture default"},
		{name: "snp only override", bootloader: "snponly-x86_64.efi"},
		{name: "path is rejected", bootloader: "ipxe/snponly-x86_64.efi", wantErr: true},
		{name: "parent path is rejected", bootloader: "../snponly-x86_64.efi", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{svcBaseURI: svc, ipxeURI: ipxeURI, ipxeBootloader: tt.bootloader}
			_, errs := cfg.validate()
			if (len(errs) > 0) != tt.wantErr {
				t.Fatalf("validate() errors=%v, wantErr=%v", errs, tt.wantErr)
			}
		})
	}
}

func TestParseConfig_LegacyIPXEBaseURIRejected(t *testing.T) {
	_, errs := parseConfig(
		"svc_base_uri=https://svc.example.test",
		"ipxe_base_uri=https://ipxe.example.test",
	)
	if len(errs) == 0 {
		t.Fatal("parseConfig() expected error for legacy ipxe_base_uri")
	}
	if !strings.Contains(errs[0].Error(), "unknown config key 'ipxe_base_uri'") {
		t.Fatalf("parseConfig() error=%q, want unknown legacy key", errs[0])
	}
}

func TestBootScriptURI_UsesConfiguredFullPath(t *testing.T) {
	tests := []struct {
		name string
		uri  string
		want string
	}{
		{
			name: "boot-service",
			uri:  "http://ipxe.example.test:8081/bootscript",
			want: "http://ipxe.example.test:8081/bootscript?mac=00:11:22:33:44:55",
		},
		{
			name: "legacy-bss",
			uri:  "http://ipxe.example.test:8081/boot/v1/bootscript",
			want: "http://ipxe.example.test:8081/boot/v1/bootscript?mac=00:11:22:33:44:55",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ipxeURI, _ := url.Parse(tt.uri)
			if got := bootScriptURIForMAC(ipxeURI, "00:11:22:33:44:55"); got != tt.want {
				t.Fatalf("bootScriptURIForMAC()=%q, want %q", got, tt.want)
			}
			if got := ipxeURI.String(); got != tt.uri {
				t.Fatalf("bootScriptURIForMAC() mutated input URI to %q, want %q", got, tt.uri)
			}
		})
	}
}

func TestTFTPBootloaderURI_UsesConfiguredBasePath(t *testing.T) {
	base, err := url.Parse("tftp://[fd00::1]:1069/ipxe")
	if err != nil {
		t.Fatalf("url.Parse(): %v", err)
	}
	if got, want := tftpBootloaderURI(base, "ipxe-x86_64.efi"), "tftp://[fd00::1]:1069/ipxe/ipxe-x86_64.efi"; got != want {
		t.Fatalf("tftpBootloaderURI()=%q, want %q", got, want)
	}
}

func TestHandler4RuleBootloaderOverride(t *testing.T) {
	oldConfig, oldCache := globalConfig, smdCache
	t.Cleanup(func() {
		globalConfig, smdCache = oldConfig, oldCache
	})

	const mac = "02:00:00:00:00:01"
	for _, tt := range []struct {
		name       string
		global     string
		ruleConfig string
		want       string
	}{
		{"global fallback", "snponly-x86_64.efi", "", "snponly-x86_64.efi"},
		{"rule overrides global", "snponly-x86_64.efi", "rule=type:Node,ipxe_bootloader:ipxe-i386.efi", "ipxe-i386.efi"},
		{"rule none restores architecture default", "snponly-x86_64.efi", "rule=type:Node,ipxe_bootloader:none", "ipxe-x86_64.efi"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{
				"svc_base_uri=https://smd.example.test",
				"ipxe_uri=https://boot.example.test/bootscript",
				"ipxe_bootloader=" + tt.global,
				"lease_time=1h",
			}
			if tt.ruleConfig != "" {
				args = append(args, tt.ruleConfig)
			}
			cfg, errs := parseConfig(args...)
			if len(errs) != 0 {
				t.Fatal(errs)
			}
			if _, errs := cfg.validate(); len(errs) != 0 {
				t.Fatal(errs)
			}
			globalConfig = cfg
			smdCache = &cache.Cache{
				EthernetInterfaces: map[string]smdclient.EthernetInterface{mac: {MACAddress: mac, ComponentID: "x0c0s0b0n0", IPAddresses: []smdclient.IPAddress{{IPAddress: "192.0.2.10"}}}},
				Components:         map[string]smdclient.Component{"x0c0s0b0n0": {ID: "x0c0s0b0n0", Type: "Node"}},
			}
			hw, err := net.ParseMAC(mac)
			if err != nil {
				t.Fatal(err)
			}
			req, err := dhcpv4.New(dhcpv4.WithHwAddr(hw), dhcpv4.WithMessageType(dhcpv4.MessageTypeDiscover))
			if err != nil {
				t.Fatal(err)
			}
			req.UpdateOption(dhcpv4.OptClientArch(iana.EFI_X86_64))
			resp, err := dhcpv4.NewReplyFromRequest(req, dhcpv4.WithMessageType(dhcpv4.MessageTypeOffer))
			if err != nil {
				t.Fatal(err)
			}
			got, ok := Handler4(req, resp)
			if !ok || got == nil {
				t.Fatal("Handler4() did not handle request")
			}
			if bootfile := string(got.Options.Get(dhcpv4.OptionBootfileName)); bootfile != tt.want {
				t.Fatalf("bootfile=%q, want %q", bootfile, tt.want)
			}
		})
	}
}

func TestHandler6BootFileURLStages(t *testing.T) {
	oldConfig, oldCache := globalConfig, smdCache
	t.Cleanup(func() {
		globalConfig = oldConfig
		smdCache = oldCache
	})

	mac := net.HardwareAddr{0, 1, 2, 3, 4, 5}
	tftpURI, err := url.Parse("tftp://[fd00::254]:69")
	if err != nil {
		t.Fatalf("url.Parse(tftp URI): %v", err)
	}
	ipxeURI, err := url.Parse("http://[fd00::254]:8081/bootscript")
	if err != nil {
		t.Fatalf("url.Parse(iPXE URI): %v", err)
	}
	leaseTime := time.Hour
	globalConfig = Config{tftpURI: tftpURI, ipxeURI: ipxeURI, leaseTime: &leaseTime}
	smdCache = &cache.Cache{
		EthernetInterfaces: map[string]smdclient.EthernetInterface{
			mac.String(): {
				MACAddress:  mac.String(),
				ComponentID: "x0c0s0b0n0",
				IPAddresses: []smdclient.IPAddress{{IPAddress: "fd00::10"}},
			},
		},
		Components: map[string]smdclient.Component{
			"x0c0s0b0n0": {ID: "x0c0s0b0n0", NID: 0, Type: "Node"},
		},
	}

	newRequest := func(modifiers ...dhcpv6.Modifier) *dhcpv6.Message {
		req, err := dhcpv6.NewMessage(append([]dhcpv6.Modifier{
			dhcpv6.WithClientID(&dhcpv6.DUIDLL{HWType: iana.HWTypeEthernet, LinkLayerAddr: mac}),
			dhcpv6.WithIAID([4]byte{1, 2, 3, 4}),
		}, modifiers...)...)
		if err != nil {
			t.Fatalf("dhcpv6.NewMessage(): %v", err)
		}
		return req
	}
	newResponse := func() *dhcpv6.Message {
		resp, err := dhcpv6.NewMessage()
		if err != nil {
			t.Fatalf("dhcpv6.NewMessage(): %v", err)
		}
		return resp
	}
	parseRule := func(input string) rule.Rule {
		r, err := rule.ParseRule(input)
		if err != nil {
			t.Fatalf("rule.ParseRule(%q): %v", input, err)
		}
		return r
	}

	tests := []struct {
		name        string
		req         *dhcpv6.Message
		bootloader  string
		rules       []rule.Rule
		withoutTFTP bool
		want        string
	}{
		{
			name: "firmware gets configured architecture bootloader",
			req:  newRequest(dhcpv6.WithArchType(iana.EFI_X86_64)),
			want: "tftp://[fd00::254]:69/ipxe-x86_64.efi",
		},
		{
			name: "ipxe gets per-node boot script",
			req:  newRequest(dhcpv6.WithArchType(iana.EFI_X86_64), dhcpv6.WithUserClass([]byte("iPXE"))),
			want: "http://[fd00::254]:8081/bootscript?mac=00:01:02:03:04:05",
		},
		{
			name: "unsupported architecture omits boot URL",
			req:  newRequest(dhcpv6.WithArchType(iana.Arch(999))),
			want: "",
		},
		{
			name:       "configured override does not require architecture",
			req:        newRequest(),
			bootloader: "snponly-x86_64.efi",
			want:       "tftp://[fd00::254]:69/snponly-x86_64.efi",
		},
		{
			name:       "rule override beats global setting",
			req:        newRequest(),
			bootloader: "ipxe-x86_64.efi",
			rules:      []rule.Rule{parseRule("type:Node,ipxe_bootloader:snponly-x86_64.efi")},
			want:       "tftp://[fd00::254]:69/snponly-x86_64.efi",
		},
		{
			name:       "rule none restores architecture default",
			req:        newRequest(dhcpv6.WithArchType(iana.EFI_X86_64)),
			bootloader: "snponly-x86_64.efi",
			rules:      []rule.Rule{parseRule("type:Node,ipxe_bootloader:none")},
			want:       "tftp://[fd00::254]:69/ipxe-x86_64.efi",
		},
		{
			name:        "firmware without tftp URI omits bootstrap URL",
			req:         newRequest(dhcpv6.WithArchType(iana.EFI_X86_64)),
			withoutTFTP: true,
			want:        "",
		},
		{
			name:        "ipxe without tftp URI gets boot script",
			req:         newRequest(dhcpv6.WithUserClass([]byte("iPXE"))),
			withoutTFTP: true,
			want:        "http://[fd00::254]:8081/bootscript?mac=00:01:02:03:04:05",
		},
	}

	baseConfig := globalConfig
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			globalConfig = baseConfig
			globalConfig.ipxeBootloader = tt.bootloader
			globalConfig.rules = tt.rules
			if tt.withoutTFTP {
				globalConfig.tftpURI = nil
			}
			got, ok := Handler6(tt.req, newResponse())
			if !ok {
				t.Fatal("Handler6() did not handle request")
			}
			msg, ok := got.(*dhcpv6.Message)
			if !ok {
				t.Fatalf("Handler6() response type=%T, want *dhcpv6.Message", got)
			}
			if bootURL := msg.Options.BootFileURL(); bootURL != tt.want {
				t.Fatalf("option 59=%q, want %q", bootURL, tt.want)
			}
		})
	}
}

func TestConfigValidate_RuleLogInheritance(t *testing.T) {
	svc, _ := url.Parse("https://svc.example.test")
	ipxe, _ := url.Parse("https://ipxe.example.test")

	// Create a config with a rule that omits Log; validate should set the
	// effective per-rule log to the global rule_log value.
	cfg := Config{svcBaseURI: svc, ipxeURI: ipxe, ruleLog: "debug"}
	cfg.rules = []rule.Rule{{Name: "r1", Log: "", Action: rule.Action{Hostname: "nid{04d}"}}}

	_, errs := cfg.validate()
	if len(errs) != 0 {
		t.Fatalf("validate() errs=%v", errs)
	}
	if cfg.rules[0].Log != "debug" {
		t.Fatalf("expected inherited rule log %q got %q", "debug", cfg.rules[0].Log)
	}

	// Explicit rule log must override global.
	cfg = Config{svcBaseURI: svc, ipxeURI: ipxe, ruleLog: "debug"}
	cfg.rules = []rule.Rule{{Name: "r1", Log: "none", Action: rule.Action{Hostname: "nid{04d}"}}}
	_, errs = cfg.validate()
	if len(errs) != 0 {
		t.Fatalf("validate() errs=%v", errs)
	}
	if cfg.rules[0].Log != "none" {
		t.Fatalf("expected explicit rule log %q got %q", "none", cfg.rules[0].Log)
	}
}

func TestConfigValidate_DefaultsApplied(t *testing.T) {
	svc, _ := url.Parse("https://svc.example.test")
	ipxe, _ := url.Parse("https://ipxe.example.test")

	cfg := Config{svcBaseURI: svc, ipxeURI: ipxe}
	warns, errs := cfg.validate()
	if len(errs) != 0 {
		t.Fatalf("validate() errs=%v", errs)
	}
	if len(warns) == 0 {
		t.Fatalf("validate() expected warnings, got none")
	}
	if cfg.cacheValid == nil || cfg.cacheValid.String() != cache.DefaultCacheValid {
		t.Fatalf("cacheValid=%v want %s", cfg.cacheValid, cache.DefaultCacheValid)
	}
	if cfg.leaseTime == nil || cfg.leaseTime.String() != defaultLeaseTime {
		t.Fatalf("leaseTime=%v want %s", cfg.leaseTime, defaultLeaseTime)
	}
	if cfg.tftpPort != tftp.DefaultTFTPPort {
		t.Fatalf("tftpPort=%d want %d", cfg.tftpPort, tftp.DefaultTFTPPort)
	}
	if cfg.tftpDir != tftp.DefaultTFTPDirectory {
		t.Fatalf("tftpDir=%q want %q", cfg.tftpDir, tftp.DefaultTFTPDirectory)
	}
	if cfg.ruleLog != "info" {
		t.Fatalf("ruleLog=%q want %q", cfg.ruleLog, "info")
	}
}

func TestParseConfig_SubnetAutoBuiltFromRules(t *testing.T) {
	base := []string{
		"svc_base_uri=https://svc.example.test",
		"ipxe_uri=https://ipxe.example.test/bootscript",
	}

	// Single rule with subnet match auto-builds SubnetContext
	args := append(base,
		"rule=subnet:10.40.1.0/24,type:Node,hostname:compute-{04d},routers:10.40.1.1,cidr:24",
	)
	cfg, errs := parseConfig(args...)
	if len(errs) != 0 {
		t.Fatalf("single rule with subnet: unexpected errors: %v", errs)
	}
	if cfg.subnetContext == nil {
		t.Fatal("single rule with subnet: subnetContext should be auto-built")
	}
	if cfg.subnetContext.Count() != 1 {
		t.Fatalf("single rule with subnet: count=%d, want 1", cfg.subnetContext.Count())
	}

	// Multiple rules with different subnets
	args = append(base,
		"rule=subnet:10.40.1.0/24,type:Node,hostname:compute-{04d},routers:10.40.1.1,cidr:24",
		"rule=subnet:10.40.3.0/24,type:Node,hostname:storage-{04d},routers:10.40.3.1,cidr:24",
	)
	cfg, errs = parseConfig(args...)
	if len(errs) != 0 {
		t.Fatalf("multiple rules with subnets: unexpected errors: %v", errs)
	}
	if cfg.subnetContext == nil {
		t.Fatal("multiple rules with subnets: subnetContext should be auto-built")
	}
	if cfg.subnetContext.Count() != 2 {
		t.Fatalf("multiple rules with subnets: count=%d, want 2", cfg.subnetContext.Count())
	}

	// Duplicate subnet across rules should not double-count
	args = append(base,
		"rule=subnet:10.40.1.0/24,type:Node,hostname:compute-{04d},routers:10.40.1.1,cidr:24",
		"rule=subnet:10.40.1.0/24,type:NodeBMC,hostname:bmc-{04d}",
	)
	cfg, errs = parseConfig(args...)
	if len(errs) != 0 {
		t.Fatalf("duplicate subnet rules: unexpected errors: %v", errs)
	}
	if cfg.subnetContext.Count() != 1 {
		t.Fatalf("duplicate subnet rules: count=%d, want 1", cfg.subnetContext.Count())
	}

	// Rules without subnet match should not create SubnetContext
	args = append(base,
		"rule=type:Node,hostname:nid{04d}",
		"rule=type:NodeBMC,hostname:bmc{04d}",
	)
	cfg, errs = parseConfig(args...)
	if len(errs) != 0 {
		t.Fatalf("rules without subnet: unexpected errors: %v", errs)
	}
	if cfg.subnetContext != nil {
		t.Fatal("rules without subnet: subnetContext should be nil")
	}
}

func TestParseConfig_SubnetWithRules(t *testing.T) {
	args := []string{
		"svc_base_uri=https://svc.example.test",
		"ipxe_uri=https://ipxe.example.test/bootscript",
		"rule=subnet:10.40.1.0/24,type:Node,hostname:compute-{04d},routers:10.40.1.1,cidr:24",
		"rule=subnet:10.40.3.0/24,type:Node,hostname:storage-{04d},routers:10.40.3.1,cidr:24",
		"rule=type:NodeBMC,hostname:bmc{04d}",
	}

	cfg, errs := parseConfig(args...)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if cfg.subnetContext == nil || cfg.subnetContext.Count() != 2 {
		t.Fatalf("expected 2 subnets in context, got %v", cfg.subnetContext)
	}
	if len(cfg.rules) != 3 {
		t.Fatalf("expected 3 rules, got %d", len(cfg.rules))
	}
	// Verify first rule has subnet match and router action
	r := cfg.rules[0]
	if len(r.Match.Subnets) != 1 {
		t.Fatalf("rule[0] expected 1 subnet match, got %d", len(r.Match.Subnets))
	}
	if len(r.Action.Routers) != 1 {
		t.Fatalf("rule[0] expected 1 router, got %d", len(r.Action.Routers))
	}
	if ones, _ := r.Action.Netmask.Size(); ones != 24 {
		t.Fatalf("rule[0] expected /24 netmask, got /%d", ones)
	}
}

func TestSetup6_InvalidConfigFails(t *testing.T) {
	if Plugin.Setup6 == nil {
		t.Fatal("Plugin.Setup6 is nil")
	}
	h, err := Plugin.Setup6()
	if err == nil {
		t.Fatalf("setup6() with no args: expected error")
	}
	if h != nil {
		t.Fatalf("setup6() with invalid config: expected nil handler")
	}
}
