// Package contract defines the managed gateway's HTTP boundary.
package contract

import (
	"bytes"
	"encoding/json"
	"errors"
)

type VPNRoutes struct {
	Torrents string `json:"torrents" enum:"paused,vpn,direct"`
	Sources  bool   `json:"sources"`
	Feeds    bool   `json:"feeds"`
	Metadata bool   `json:"metadata"`
}

type VPNProvider struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	WireGuard bool   `json:"wireguard"`
	OpenVPN   bool   `json:"openvpn"`
}

type Settings struct {
	Revision int       `json:"revision" minimum:"0"`
	Provider string    `json:"provider"`
	Protocol string    `json:"protocol" enum:"wireguard,openvpn"`
	Country  string    `json:"country,omitempty"`
	Region   string    `json:"region,omitempty"`
	Server   string    `json:"server,omitempty"`
	Routes   VPNRoutes `json:"routes"`
}

type VPNSave struct {
	Settings
	// Replace as a set. Never carry login details across providers.
	Replace       bool   `json:"replace,omitempty"`
	Username      string `json:"username,omitempty" writeOnly:"true"`
	Password      string `json:"password,omitempty" writeOnly:"true"`
	PrivateKey    string `json:"private_key,omitempty" writeOnly:"true"`
	PresharedKey  string `json:"preshared_key,omitempty" writeOnly:"true"`
	Address       string `json:"address,omitempty" writeOnly:"true"`
	Profile       string `json:"profile,omitempty" writeOnly:"true"`
	ConfirmDirect bool   `json:"confirm_direct,omitempty"`
}

// Reject partial policy updates. An omitted or null checkbox must never
// turn a protected route into direct traffic.
func (s *VPNSave) UnmarshalJSON(data []byte) error {
	type plain VPNSave
	var value plain
	var required struct {
		Revision *int
		Routes   struct{ Sources, Feeds, Metadata *bool }
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&value) != nil || json.Unmarshal(data, &required) != nil || required.Revision == nil || required.Routes.Sources == nil || required.Routes.Feeds == nil || required.Routes.Metadata == nil {
		return errors.New("invalid VPN settings")
	}
	*s = VPNSave(value)
	return nil
}

// VPNLocations contains display hints from the gateway image, never credentials
// or server addresses. Omitted on ordinary health polls.
type VPNLocations struct {
	Provider  string   `json:"provider"`
	Protocol  string   `json:"protocol"`
	Countries []string `json:"countries,omitempty"`
	Regions   []string `json:"regions,omitempty"`
}

type VPNStatus struct {
	Locations []VPNLocations `json:"locations,omitempty"`
	Settings
	Managed    bool          `json:"managed"`
	Providers  []VPNProvider `json:"providers,omitempty"`
	State      string        `json:"state" enum:"external,setup,connecting,connected,blocked,testing"`
	ExitIP     string        `json:"exit_ip,omitempty"`
	Checked    string        `json:"checked,omitempty" format:"date-time"`
	KillSwitch string        `json:"kill_switch,omitempty" enum:"blocked,exposed,inconclusive"`
	Message    string        `json:"message,omitempty"`
}

type VPNAction struct {
	Revision int    `json:"revision" minimum:"1"`
	Action   string `json:"action" enum:"reconnect,test"`
}
