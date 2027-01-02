package main

import (
	"slices"
	"testing"
)

func TestLocationSuggestions(t *testing.T) {
	rows := []location{{"wireguard", "Canada", "Ontario"}, {"wireguard", "Canada", "Alberta"}, {"openvpn", "", "Netherlands"}, {"wireguard", "bad,value", ""}, {"wireguard", "", "Ontario"}}
	group := locations("fixture", "wireguard", rows)
	if !slices.Equal(group.Countries, []string{"Canada"}) || !slices.Equal(group.Regions, []string{"Alberta", "Ontario"}) {
		t.Fatal(group)
	}
	pia := locations("pia", "wireguard", rows)
	if pia.Protocol != "wireguard" || !slices.Equal(pia.Regions, []string{"Netherlands"}) {
		t.Fatal(pia)
	}
}
