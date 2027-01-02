package vpn

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/flagon-io/cask/services/vpn/contract"
)

// Match the protocol allowlist in the pinned Gluetun release. Providers
// requiring certificates use the custom OpenVPN profile importer.
var Providers = []contract.VPNProvider{
	{ID: "custom", Label: "Custom provider", WireGuard: true, OpenVPN: true},
	{ID: "pia", Label: "Private Internet Access", WireGuard: true, OpenVPN: true},
	{ID: "protonvpn", Label: "Proton VPN", WireGuard: true, OpenVPN: true},
	{ID: "nordvpn", Label: "NordVPN", WireGuard: true, OpenVPN: true},
	{ID: "mullvad", Label: "Mullvad", WireGuard: true},
	{ID: "surfshark", Label: "Surfshark", WireGuard: true, OpenVPN: true},
	{ID: "ivpn", Label: "IVPN", WireGuard: true, OpenVPN: true},
	{ID: "airvpn", Label: "AirVPN", WireGuard: true},
	{ID: "windscribe", Label: "Windscribe", WireGuard: true, OpenVPN: true},
	{ID: "fastestvpn", Label: "FastestVPN", WireGuard: true, OpenVPN: true},
	{ID: "expressvpn", Label: "ExpressVPN", OpenVPN: true},
	{ID: "ipvanish", Label: "IPVanish", OpenVPN: true},
	{ID: "privatevpn", Label: "PrivateVPN", OpenVPN: true},
	{ID: "purevpn", Label: "PureVPN", OpenVPN: true},
	{ID: "torguard", Label: "TorGuard", OpenVPN: true},
	{ID: "privado", Label: "PrivadoVPN", OpenVPN: true},
}

var selection = regexp.MustCompile(`^[\p{L}0-9 ._()'-]{0,100}$`)

// ValidLocation accepts a single nonempty provider filter for setup suggestions.
func ValidLocation(name string) bool { return name != "" && selection.MatchString(name) }

func prepare(old, in contract.VPNSave) (contract.VPNSave, error) {
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	in.Protocol = strings.ToLower(strings.TrimSpace(in.Protocol))
	in.Country, in.Region, in.Server = strings.TrimSpace(in.Country), strings.TrimSpace(in.Region), strings.TrimSpace(in.Server)
	if in.Provider == "private internet access" || in.Provider == "privateinternetaccess" {
		in.Provider = "pia"
	}
	i := slices.IndexFunc(Providers, func(p contract.VPNProvider) bool { return p.ID == in.Provider })
	wg := in.Protocol == "wireguard"
	if i < 0 || !(wg && Providers[i].WireGuard || in.Protocol == "openvpn" && Providers[i].OpenVPN) {
		return in, errors.New("Choose a supported provider and protocol.")
	}
	if !slices.Contains([]string{"paused", "vpn", "direct"}, in.Routes.Torrents) {
		return in, errors.New("Choose torrent routing.")
	}
	if in.Routes.Torrents == "direct" && old.Routes.Torrents != "direct" && !in.ConfirmDirect {
		return in, errors.New("Confirm direct peer traffic before saving.")
	}
	if !selection.MatchString(in.Country) || !selection.MatchString(in.Region) || !selection.MatchString(in.Server) {
		return in, errors.New("Enter one country, region and server at most.")
	}
	if !in.Replace {
		if old.Revision == 0 || old.Provider != in.Provider || old.Protocol != in.Protocol {
			return in, errors.New("Supply new credentials for this provider and protocol.")
		}
		if in.Password != "" || in.Username != "" || in.Address != "" || in.Profile != "" || in.PrivateKey != "" || in.PresharedKey != "" {
			return in, errors.New("Choose replace credentials to change saved values.")
		}
		settings := in.Settings
		in = old
		in.Settings = settings
	}
	in.Replace = false
	in.ConfirmDirect = false
	for _, s := range []string{in.Username, in.Password, in.PrivateKey, in.Address, in.PresharedKey} {
		if len(s) > 512 || strings.ContainsAny(s, "\x00\r\n") {
			return in, errors.New("Invalid VPN credential.")
		}
	}
	in.Profile = strings.TrimPrefix(in.Profile, "\uFEFF")
	if len(in.Profile) > 65536 || strings.ContainsRune(in.Profile, 0) {
		return in, errors.New("Use a profile up to 64 KiB.")
	}
	usesKey := wg && in.Provider != "custom" && in.Provider != "pia"
	if (!usesKey && (in.PrivateKey != "" || in.PresharedKey != "" || in.Address != "")) ||
		(wg && in.Provider != "pia" && (in.Username != "" || in.Password != "")) ||
		(in.Provider != "custom" && in.Profile != "") {
		return in, errors.New("Remove credentials for other protocols before saving.")
	}
	if in.Provider == "custom" {
		if in.Region != "" || in.Country != "" || in.Server != "" {
			return in, errors.New("Choose the endpoint inside the custom profile.")
		}
		if wg {
			_, err := wireGuard(in.Profile)
			return in, err
		}
		profile, err := openVPN(in.Profile)
		if err != nil {
			return in, err
		}
		if strings.Contains(profile, "auth-user-pass") && (in.Username == "" || in.Password == "") {
			return in, errors.New("Add OpenVPN login credentials for this profile.")
		}
		in.Profile = profile
	} else if !wg || in.Provider == "pia" {
		if in.Username == "" || in.Password == "" {
			return in, errors.New("Supply your VPN service username and password.")
		}
		if wg && (in.Region == "" || in.Country != "" || in.Server != "") {
			return in, errors.New("Choose a single PIA WireGuard region.")
		}
	} else {
		if !validKey(in.PrivateKey) || in.PresharedKey != "" && !validKey(in.PresharedKey) || in.Provider == "airvpn" && in.PresharedKey == "" {
			return in, errors.New("Check the WireGuard private key and any required preshared key.")
		}
		if in.Address == "" && (in.Provider == "protonvpn" || in.Provider == "nordvpn") {
			return in, nil
		}
		if !validAddress(in.Address) {
			return in, errors.New("Enter the provider's IPv4 tunnel address with its prefix.")
		}
	}
	return in, nil
}
