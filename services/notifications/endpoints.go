package notifications

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/flagon-io/cask/services/notifications/contract"
)

// The operator chooses exact receivers. Administrators can bind a credential
// to a named receiver but cannot use a destination as an arbitrary HTTP client.
type receiver struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
}

var receiverName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)
var receiverToken = regexp.MustCompile(`^[a-zA-Z0-9._~+/=-]{8,256}$`)

func validReceiver(r receiver) bool {
	u, err := url.Parse(r.URL)
	return err == nil && len(r.URL) <= 1024 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && !strings.Contains(r.URL, "#") && (r.Provider == "webhook" || r.Provider == "gotify" && strings.HasSuffix(u.Path, "/message") && u.RawQuery == "")
}
func parseReceivers(raw string) (map[string]receiver, error) {
	if raw == "" {
		return nil, nil
	}
	var targets map[string]receiver
	invalid := errors.New("Invalid CASK_NOTIFICATION_ENDPOINTS. Configure named HTTPS webhook or Gotify receivers")
	if json.Unmarshal([]byte(raw), &targets) != nil || targets == nil || len(targets) > 32 {
		return nil, invalid
	}
	for name, target := range targets {
		if !receiverName.MatchString(name) || !validReceiver(target) {
			return nil, invalid
		}
	}
	return targets, nil
}
func (c deliveryClient) receivers() []contract.NotificationReceiver {
	var out []contract.NotificationReceiver
	for name, target := range c.targets {
		out = append(out, contract.NotificationReceiver{Name: name, Provider: target.Provider})
	}
	slices.SortFunc(out, func(a, b contract.NotificationReceiver) int { return strings.Compare(a.Name, b.Name) })
	return out
}
func (c deliveryClient) permits(d destination) bool {
	if d.Receiver == "" {
		return true
	}
	target, ok := c.targets[d.Receiver]
	return ok && target.Provider == d.Provider && target.URL == d.TargetURL
}
