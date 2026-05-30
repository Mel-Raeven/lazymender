package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFromFileWithProfiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
server_url = "https://mender.example.com"
pat = "abc"

[[profiles]]
name = "bootstrap"
artifact_name = "docker-app-v1"
[profiles.config]
timezone = "Europe/Amsterdam"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ServerURL != "https://mender.example.com" {
		t.Errorf("ServerURL = %q", cfg.ServerURL)
	}
	p, ok := cfg.Profile("bootstrap")
	if !ok {
		t.Fatal("profile bootstrap not found")
	}
	if p.ArtifactName != "docker-app-v1" || p.Config["timezone"] != "Europe/Amsterdam" {
		t.Errorf("profile not parsed correctly: %+v", p)
	}
}

func TestEnvOverridesAndMissingPAT(t *testing.T) {
	t.Setenv(EnvPAT, "")
	_, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err == nil {
		t.Fatal("expected error when PAT missing")
	}

	t.Setenv(EnvServerURL, "https://override.example.com")
	t.Setenv(EnvPAT, "envtoken")
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ServerURL != "https://override.example.com" || cfg.PAT != "envtoken" {
		t.Errorf("env overrides not applied: %+v", cfg)
	}
}

func TestExampleConfigInRepoIsValid(t *testing.T) {
	src := filepath.Join("..", "..", "config.example.toml")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("example config not found: %v", err)
	}
	// Copy into a temp dir so loading (which may migrate profiles) does not
	// write into the repository.
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("config.example.toml failed to load: %v", err)
	}
}

func TestProfilesExampleInRepoIsValid(t *testing.T) {
	src := filepath.Join("..", "..", "profiles.example.toml")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("example profiles not found: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("pat = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, profilesFileName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatalf("profiles.example.toml failed to load: %v", err)
	}
	if len(cfg.Profiles) == 0 {
		t.Error("expected example profiles to define at least one profile")
	}
}

// TestProfilesMigratedFromConfig verifies legacy [[profiles]] in config.toml
// are migrated into a dedicated profiles.toml on first load.
func TestProfilesMigratedFromConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `pat = "x"
[[profiles]]
name = "legacy"
artifact_name = "art"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	pf := filepath.Join(dir, profilesFileName)
	if _, err := os.Stat(pf); err != nil {
		t.Fatalf("expected migrated profiles file at %s: %v", pf, err)
	}
	if _, ok := cfg.Profile("legacy"); !ok {
		t.Error("legacy profile missing after migration")
	}
}

// TestAddAndDeleteProfile exercises the create/delete persistence path.
func TestAddAndDeleteProfile(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{}
	cfg.SetProfilesPath(filepath.Join(dir, profilesFileName))

	if err := cfg.AddProfile(Profile{Name: "p1", ArtifactName: "a1"}); err != nil {
		t.Fatalf("AddProfile: %v", err)
	}
	if err := cfg.AddProfile(Profile{Name: "p1", ArtifactName: "a2"}); err == nil {
		t.Error("expected duplicate name to be rejected")
	}
	if err := cfg.AddProfile(Profile{Name: "", ArtifactName: "a"}); err == nil {
		t.Error("expected empty name to be rejected")
	}
	if err := cfg.AddProfile(Profile{Name: "p2", ArtifactName: ""}); err == nil {
		t.Error("expected empty artifact to be rejected")
	}

	// Reload from disk and confirm only the valid profile persisted.
	reloaded := &Config{}
	reloaded.SetProfilesPath(cfg.ProfilesPath())
	if err := reloaded.loadProfiles(); err != nil {
		t.Fatalf("loadProfiles: %v", err)
	}
	if len(reloaded.Profiles) != 1 || reloaded.Profiles[0].Name != "p1" {
		t.Fatalf("unexpected profiles after reload: %+v", reloaded.Profiles)
	}

	if err := cfg.DeleteProfile(0); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}
	if len(cfg.Profiles) != 0 {
		t.Errorf("expected no profiles after delete, got %+v", cfg.Profiles)
	}
}

// TestUpdateProfile covers editing (e.g. swapping the artifact) with
// self-exclusion on the uniqueness check.
func TestUpdateProfile(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{}
	cfg.SetProfilesPath(filepath.Join(dir, profilesFileName))

	if err := cfg.AddProfile(Profile{Name: "a", ArtifactName: "art-1"}); err != nil {
		t.Fatalf("AddProfile a: %v", err)
	}
	if err := cfg.AddProfile(Profile{Name: "b", ArtifactName: "art-1"}); err != nil {
		t.Fatalf("AddProfile b: %v", err)
	}

	// Swap the artifact and keep the same name (self-exclusion must allow it).
	if err := cfg.UpdateProfile(0, Profile{Name: "a", ArtifactName: "art-2"}); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if cfg.Profiles[0].ArtifactName != "art-2" {
		t.Errorf("artifact not updated: %+v", cfg.Profiles[0])
	}

	// Renaming onto another profile's name must fail.
	if err := cfg.UpdateProfile(0, Profile{Name: "b", ArtifactName: "art-2"}); err == nil {
		t.Error("expected duplicate name rejection on update")
	}

	// Out-of-range index must fail.
	if err := cfg.UpdateProfile(9, Profile{Name: "z", ArtifactName: "art"}); err == nil {
		t.Error("expected out-of-range error")
	}

	// Confirm persistence round-trips.
	reloaded := &Config{}
	reloaded.SetProfilesPath(cfg.ProfilesPath())
	if err := reloaded.loadProfiles(); err != nil {
		t.Fatalf("loadProfiles: %v", err)
	}
	if p, ok := reloaded.Profile("a"); !ok || p.ArtifactName != "art-2" {
		t.Errorf("update not persisted: %+v (ok=%v)", p, ok)
	}
}

func TestDuplicateProfileRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.toml")
	content := `
pat = "x"
[[profiles]]
name = "a"
artifact_name = "art"
[[profiles]]
name = "a"
artifact_name = "art2"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected duplicate profile error")
	}
}
