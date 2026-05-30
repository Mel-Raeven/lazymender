// Package config loads lazymender configuration: server URL, Personal Access
// Token, and named provisioning profiles used by the sequential deploy wizard.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// EnvServerURL and EnvPAT override the values from the config file when set.
const (
	EnvServerURL = "MENDER_SERVER_URL"
	EnvPAT       = "MENDER_PAT"

	DefaultServerURL = "https://hosted.mender.io"
)

// Profile is a named provisioning recipe for the sequential deploy feature.
// Config holds the desired device configuration key/values, and ArtifactName
// is the release/artifact deployed after the configuration is applied.
type Profile struct {
	Name         string            `toml:"name"`
	ArtifactName string            `toml:"artifact_name"`
	Config       map[string]string `toml:"config"`
}

// Config is the top-level application configuration.
type Config struct {
	ServerURL string    `toml:"server_url"`
	PAT       string    `toml:"pat"`
	Profiles  []Profile `toml:"profiles"`

	// path is the file the config was loaded from (informational).
	path string
	// profilesPath is the file profiles are loaded from and saved to.
	profilesPath string
}

// Path returns the file the config was loaded from.
func (c *Config) Path() string { return c.path }

// Profile returns the profile with the given name, if present.
func (c *Config) Profile(name string) (Profile, bool) {
	for _, p := range c.Profiles {
		if p.Name == name {
			return p, true
		}
	}
	return Profile{}, false
}

// DefaultPath returns the standard config location, honoring XDG_CONFIG_HOME.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "lazymender", "config.toml"), nil
}

// Load reads configuration from path (or DefaultPath when empty), then applies
// environment overrides. A missing file is not an error as long as the required
// values are supplied via the environment.
func Load(path string) (*Config, error) {
	var err error
	if path == "" {
		if path, err = DefaultPath(); err != nil {
			return nil, err
		}
	}

	cfg := &Config{ServerURL: DefaultServerURL, path: path, profilesPath: profilesPathFor(path)}

	data, readErr := os.ReadFile(path)
	switch {
	case readErr == nil:
		if err := toml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path, err)
		}
		cfg.path = path
	case errors.Is(readErr, os.ErrNotExist):
		// Fine: rely on env overrides.
	default:
		return nil, fmt.Errorf("reading %s: %w", path, readErr)
	}

	if v := os.Getenv(EnvServerURL); v != "" {
		cfg.ServerURL = v
	}
	if v := os.Getenv(EnvPAT); v != "" {
		cfg.PAT = v
	}
	// Tokens pasted from a file or `$(cat …)` often carry a trailing newline or
	// stray spaces, which corrupt the Authorization header and yield a 401.
	cfg.PAT = strings.TrimSpace(cfg.PAT)
	cfg.ServerURL = strings.TrimSpace(cfg.ServerURL)
	if cfg.ServerURL == "" {
		cfg.ServerURL = DefaultServerURL
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	// Profiles live in a dedicated profiles.toml (migrated automatically from
	// any legacy [[profiles]] still present in config.toml).
	if err := cfg.loadProfiles(); err != nil {
		return nil, err
	}
	if err := cfg.validateProfiles(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.PAT == "" {
		return fmt.Errorf("no Personal Access Token configured: set %s or add 'pat' to %s", EnvPAT, c.path)
	}
	return nil
}

// validateProfiles enforces unique non-empty names and an artifact for each
// loaded profile.
func (c *Config) validateProfiles() error {
	seen := map[string]bool{}
	for _, p := range c.Profiles {
		if p.Name == "" {
			return errors.New("profile with empty name in profiles file")
		}
		if seen[p.Name] {
			return fmt.Errorf("duplicate profile name %q", p.Name)
		}
		seen[p.Name] = true
		if p.ArtifactName == "" {
			return fmt.Errorf("profile %q is missing artifact_name", p.Name)
		}
	}
	return nil
}

// DemoProfiles returns sample provisioning profiles used by `lazymender -mock`
// so the Sequential Deploy wizard is usable without any configuration. The
// artifact names match those seeded by the mock server.
func DemoProfiles() []Profile {
	return []Profile{
		{
			Name:         "robot-bootstrap",
			ArtifactName: "docker-app-v1.4",
			Config: map[string]string{
				"timezone": "Europe/Amsterdam",
				"fleet_id": "north-1",
			},
		},
		{
			Name:         "os-only",
			ArtifactName: "robot-os-v2.3",
			Config:       map[string]string{},
		},
	}
}

// Example returns a commented sample config users can copy.
func Example() string {
	return `# lazymender configuration
server_url = "` + DefaultServerURL + `"
pat = "paste-your-personal-access-token-here"

# Provisioning profiles for the Sequential Deploy wizard live in a separate
# profiles.toml next to this file. Create and delete them from the Sequential
# tab (n = new, x = delete), or edit profiles.toml by hand:
#
#   [[profiles]]
#   name = "robot-bootstrap"
#   artifact_name = "docker-app-v1.4"
#   [profiles.config]
#   timezone = "Europe/Amsterdam"
#   fleet_id = "north-1"
`
}
