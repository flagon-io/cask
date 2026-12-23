package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
)

const maxSources = 8
const maxConfigBytes = 64 << 10

var validID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

type SourceConfig struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	URL       string `json:"url"`
	PlayerURL string `json:"player_url,omitempty"`
	APIKey    string `json:"apiKey"`
}
type Config struct {
	Sources []SourceConfig `json:"sources"`
}

// LoadConfig accepts a local, operator-controlled JSON file. Absent config
// means an empty inventory; an explicitly malformed file fails startup.
func LoadConfig(path string) (Config, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, errors.New("cannot open integrations configuration")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(data) > maxConfigBytes {
		return Config{}, errors.New("invalid integrations configuration size")
	}
	var cfg Config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, errors.New("invalid integrations configuration JSON")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return Config{}, errors.New("invalid integrations configuration JSON")
	}
	return cfg, cfg.Validate()
}
func (c Config) Validate() error {
	if len(c.Sources) > maxSources {
		return fmt.Errorf("at most %d integrations are supported", maxSources)
	}
	seen := map[string]bool{}
	for i, source := range c.Sources {
		label := fmt.Sprintf("integration %d", i+1)
		if !validID.MatchString(source.ID) || seen[source.ID] {
			return fmt.Errorf("%s: invalid or duplicate id", label)
		}
		seen[source.ID] = true
		if strings.TrimSpace(source.Name) == "" || len(source.Name) > 100 {
			return fmt.Errorf("%s: invalid name", label)
		}
		if source.Kind != "radarr" && source.Kind != "sonarr" && source.Kind != "plex" && source.Kind != "jellyfin" && source.Kind != "emby" {
			return fmt.Errorf("%s: unsupported kind", label)
		}
		if source.PlayerURL != "" {
			p, err := url.Parse(source.PlayerURL)
			if (source.Kind != "jellyfin" && source.Kind != "emby") || len(source.PlayerURL) > 2048 || err != nil || p.Hostname() == "" || (p.Scheme != "https" && p.Scheme != "http") || p.RawQuery != "" || p.Fragment != "" || p.User != nil || p.ForceQuery || strings.ContainsAny(p.Path, "\\?#") || strings.Contains(p.Path, "..") {
				return fmt.Errorf("%s: invalid player URL", label)
			}
		}
		if len(source.URL) > 2048 {
			return fmt.Errorf("%s: invalid base URL", label)
		}
		u, err := url.Parse(source.URL)
		if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
			return fmt.Errorf("%s: invalid base URL", label)
		}
		if strings.TrimSpace(source.APIKey) == "" || len(source.APIKey) > 1024 || strings.ContainsAny(source.APIKey, "\r\n\x00") || (source.Kind == "jellyfin" && strings.ContainsAny(source.APIKey, "\"\\, ")) {
			return fmt.Errorf("%s: invalid API key", label)
		}
	}
	return nil
}
