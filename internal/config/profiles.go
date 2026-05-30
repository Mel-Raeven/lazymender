package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// profilesFileName is the dedicated file profiles live in, kept separate from
// the main config so the wizard can create and delete them freely.
const profilesFileName = "profiles.toml"

// profilesFile is the on-disk representation of profiles.toml.
type profilesFile struct {
	Profiles []Profile `toml:"profiles"`
}

// ProfilesPath returns the file profiles are persisted to.
func (c *Config) ProfilesPath() string { return c.profilesPath }

// SetProfilesPath overrides where profiles are loaded from and saved to.
func (c *Config) SetProfilesPath(path string) { c.profilesPath = path }

// DefaultProfilesPath returns the standard profiles.toml location, alongside
// the default config file.
func DefaultProfilesPath() (string, error) {
	cfgPath, err := DefaultPath()
	if err != nil {
		return "", err
	}
	return profilesPathFor(cfgPath), nil
}

// profilesPathFor returns the profiles.toml that sits next to a config file.
func profilesPathFor(configPath string) string {
	if configPath == "" {
		return profilesFileName
	}
	return filepath.Join(filepath.Dir(configPath), profilesFileName)
}

// loadProfiles reads profiles from profiles.toml. When that file is absent but
// the (legacy) config carried profiles, those are migrated into the new file so
// they survive the move out of config.toml.
func (c *Config) loadProfiles() error {
	if c.profilesPath == "" {
		c.profilesPath = profilesPathFor(c.path)
	}

	data, err := os.ReadFile(c.profilesPath)
	switch {
	case err == nil:
		var pf profilesFile
		if err := toml.Unmarshal(data, &pf); err != nil {
			return fmt.Errorf("parsing %s: %w", c.profilesPath, err)
		}
		c.Profiles = pf.Profiles
		return nil
	case errors.Is(err, os.ErrNotExist):
		// No profiles file yet. Migrate any legacy profiles from config.toml.
		if len(c.Profiles) > 0 {
			return c.SaveProfiles()
		}
		return nil
	default:
		return fmt.Errorf("reading %s: %w", c.profilesPath, err)
	}
}

// SaveProfiles writes the current profiles to profiles.toml, creating the
// parent directory if necessary.
func (c *Config) SaveProfiles() error {
	if c.profilesPath == "" {
		c.profilesPath = profilesPathFor(c.path)
	}
	if dir := filepath.Dir(c.profilesPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", dir, err)
		}
	}

	var buf strings.Builder
	buf.WriteString("# lazymender provisioning profiles for the Sequential Deploy wizard.\n")
	buf.WriteString("# Managed by lazymender; you can also edit it by hand.\n\n")
	if err := toml.NewEncoder(&buf).Encode(profilesFile{Profiles: c.Profiles}); err != nil {
		return fmt.Errorf("encoding profiles: %w", err)
	}
	if err := os.WriteFile(c.profilesPath, []byte(buf.String()), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", c.profilesPath, err)
	}
	return nil
}

// validateProfile checks required fields and name uniqueness. skipIdx is the
// index to ignore during the uniqueness check (use -1 when adding).
func (c *Config) validateProfile(p *Profile, skipIdx int) error {
	p.Name = strings.TrimSpace(p.Name)
	p.ArtifactName = strings.TrimSpace(p.ArtifactName)
	if p.Name == "" {
		return errors.New("profile name is required")
	}
	if p.ArtifactName == "" {
		return errors.New("artifact name is required")
	}
	for i, existing := range c.Profiles {
		if i != skipIdx && existing.Name == p.Name {
			return fmt.Errorf("a profile named %q already exists", p.Name)
		}
	}
	if p.Config == nil {
		p.Config = map[string]string{}
	}
	return nil
}

// AddProfile validates and appends a profile, then persists the result.
func (c *Config) AddProfile(p Profile) error {
	if err := c.validateProfile(&p, -1); err != nil {
		return err
	}
	c.Profiles = append(c.Profiles, p)
	return c.SaveProfiles()
}

// UpdateProfile validates and replaces the profile at idx, then persists.
func (c *Config) UpdateProfile(idx int, p Profile) error {
	if idx < 0 || idx >= len(c.Profiles) {
		return fmt.Errorf("profile index %d out of range", idx)
	}
	if err := c.validateProfile(&p, idx); err != nil {
		return err
	}
	c.Profiles[idx] = p
	return c.SaveProfiles()
}

// DeleteProfile removes the profile at idx and persists the result.
func (c *Config) DeleteProfile(idx int) error {
	if idx < 0 || idx >= len(c.Profiles) {
		return fmt.Errorf("profile index %d out of range", idx)
	}
	c.Profiles = append(c.Profiles[:idx], c.Profiles[idx+1:]...)
	return c.SaveProfiles()
}
