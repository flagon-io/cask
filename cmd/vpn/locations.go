package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/vpn"
	"github.com/flagon-io/cask/services/vpn/contract"
)

// Build a small offline directory from the same Gluetun binary that selects
// servers. Do not ship host lists or require internet access to edit a VPN.
func writeLocations(w io.Writer) error {
	var groups []contract.VPNLocations
	for _, provider := range vpn.Providers {
		if provider.ID == "custom" {
			continue
		}
		flag := provider.ID
		if flag == "pia" {
			flag = "private-internet-access"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, "/gluetun-entrypoint", "format-servers", "-format", "json", "-"+flag)
		cmd.Env = []string{"HOME=/root", "PATH=/usr/bin:/bin"}
		raw, err := cmd.Output()
		cancel()
		var rows []location
		if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
			return fmt.Errorf("cannot read bundled %s locations", provider.ID)
		}
		for _, protocol := range []string{"openvpn", "wireguard"} {
			if protocol == "openvpn" && !provider.OpenVPN || protocol == "wireguard" && !provider.WireGuard {
				continue
			}
			group := locations(provider.ID, protocol, rows)
			if len(group.Countries)+len(group.Regions) == 0 {
				return fmt.Errorf("no bundled locations for %s %s", provider.ID, protocol)
			}
			groups = append(groups, group)
		}
	}
	return json.NewEncoder(w).Encode(groups)
}

type location struct{ VPN, Country, Region string }

func locations(provider, protocol string, rows []location) contract.VPNLocations {
	group := contract.VPNLocations{Provider: provider, Protocol: protocol}
	countries, regions := map[string]bool{}, map[string]bool{}
	// PIA WireGuard uses the separate registration helper. Region names
	// from the OpenVPN list are suggestions only, never a server override.
	if provider == "pia" {
		protocol = "openvpn"
	}
	for _, row := range rows {
		if row.VPN != protocol {
			continue
		}
		if country := strings.TrimSpace(row.Country); vpn.ValidLocation(country) {
			countries[country] = true
		}
		if region := strings.TrimSpace(row.Region); vpn.ValidLocation(region) {
			regions[region] = true
		}
	}
	group.Countries = slices.Sorted(maps.Keys(countries))
	group.Regions = slices.Sorted(maps.Keys(regions))
	return group
}
