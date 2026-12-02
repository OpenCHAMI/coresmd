// SPDX-FileCopyrightText: © 2024-2025 Triad National Security, LLC.
// SPDX-FileCopyrightText: © 2026 OpenCHAMI a Series of LF Projects, LLC
//
// SPDX-License-Identifier: MIT

package ipxe

import (
	"encoding/binary"
	"strings"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/iana"
	"github.com/sirupsen/logrus"
)

// IsBootloaderFilename reports whether name is a single TFTP-root filename.
func IsBootloaderFilename(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\\`)
}

func ServeIPXEBootloader(l *logrus.Entry, req, resp *dhcpv4.DHCPv4) (*dhcpv4.DHCPv4, bool) {
	return ServeIPXEBootloaderWithOverride(l, req, resp, "")
}

// ServeIPXEBootloaderWithOverride serves a configured bootloader filename when
// present, otherwise it selects the published binary for the client
// architecture.
func ServeIPXEBootloaderWithOverride(l *logrus.Entry, req, resp *dhcpv4.DHCPv4, bootloaderOverride string) (*dhcpv4.DHCPv4, bool) {
	if l == nil {
		l = logrus.NewEntry(logrus.New())
	}
	if bootloaderOverride != "" {
		l.WithField("mac", req.ClientHWAddr).Debugf("using configured iPXE bootloader %q", bootloaderOverride)
		resp.Options.Update(dhcpv4.OptBootFileName(bootloaderOverride))
		return resp, true
	}
	if req.Options.Has(dhcpv4.OptionClientSystemArchitectureType) {
		var carch iana.Arch
		carchBytes := req.Options.Get(dhcpv4.OptionClientSystemArchitectureType)
		l.WithField("mac", req.ClientHWAddr).Debugf("client architecture is %v (%q)", carchBytes, string(carchBytes))
		carch = iana.Arch(binary.BigEndian.Uint16(carchBytes))
		if bootloader, ok := BootloaderForArch(carch); ok {
			resp.Options.Update(dhcpv4.OptBootFileName(bootloader))
			return resp, true
		}
		l.WithFields(logrus.Fields{
			"mac":     req.ClientHWAddr,
			"arch_id": carch,
			"arch":    carch.String(),
		}).Info("no iPXE bootloader available for unknown architecture)")
		return resp, false
	} else {
		l.WithField("mac", req.ClientHWAddr).Infof("client did not present an architecture, unable to provide correct iPXE bootloader")
		return resp, false
	}
}

// BootloaderForArch returns the iPXE binary published for a client
// architecture. The returned filenames are present in OpenCHAMI/ipxe-binaries.
func BootloaderForArch(arch iana.Arch) (string, bool) {
	switch arch {
	case iana.INTEL_X86PC:
		return "undionly.kpxe", true
	case iana.EFI_IA32:
		return "ipxe-i386.efi", true
	case iana.EFI_X86_64:
		return "ipxe-x86_64.efi", true
	case iana.EFI_ARM32:
		return "ipxe-arm32.efi", true
	case iana.EFI_ARM64:
		return "ipxe-arm64.efi", true
	default:
		return "", false
	}
}
