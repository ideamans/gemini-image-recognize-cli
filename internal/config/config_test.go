package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolate points the config directory at a temporary tree and clears every
// environment variable that takes part in resolution, so that a developer's own
// GEMINI_API_KEY cannot make these tests pass.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	for _, name := range APIKeyEnvNames {
		t.Setenv(name, "")
	}
	t.Setenv("GEMINI_IMAGE_RECOGNIZE_PROFILE", "")
	t.Setenv("GEMINI_IMAGE_RECOGNIZE_MODEL", "")
	t.Setenv("GEMINI_IMAGE_RECOGNIZE_API_BASE", "")
	t.Setenv("GEMINI_API_BASE", "")
	return filepath.Join(dir, dirName)
}

func TestResolveWithNothingConfiguredExplainsTheFix(t *testing.T) {
	isolate(t)

	_, err := Resolve(Options{})
	if err == nil {
		t.Fatal("expected an error when nothing is configured")
	}
	if !strings.Contains(err.Error(), "GEMINI_API_KEY") || !strings.Contains(err.Error(), "configure") {
		t.Errorf("the error must name both routes to a key, got: %v", err)
	}
}

func TestResolvePrefersTheEnvironmentOverAProfile(t *testing.T) {
	isolate(t)
	if err := SetProfile("default", Profile{Model: "pro"}, "profile-key"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEMINI_API_KEY", "env-key")

	creds, err := Resolve(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "env-key" {
		t.Errorf("api key = %q, want the environment to win", creds.APIKey)
	}
	if creds.Source != "env" {
		t.Errorf("source = %q, want env", creds.Source)
	}
}

func TestResolvePrefersTheFlagOverEverything(t *testing.T) {
	isolate(t)
	t.Setenv("GEMINI_API_KEY", "env-key")

	creds, err := Resolve(Options{APIKey: "flag-key"})
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "flag-key" {
		t.Errorf("api key = %q, want the flag to win", creds.APIKey)
	}
}

func TestResolveReadsTheNamedProfileAndReportsIt(t *testing.T) {
	isolate(t)
	if err := SetProfile("default", Profile{}, "default-key"); err != nil {
		t.Fatal(err)
	}
	if err := SetProfile("client-a", Profile{Model: "flash-lite", APIBase: "https://proxy.example"}, "client-a-key"); err != nil {
		t.Fatal(err)
	}

	creds, err := Resolve(Options{Profile: "client-a"})
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "client-a-key" {
		t.Errorf("api key = %q, want client-a-key", creds.APIKey)
	}
	if creds.Source != "profile:client-a" {
		t.Errorf("source = %q, want profile:client-a — an agent has to be able to say which account it is using", creds.Source)
	}
	if creds.Model != "flash-lite" || creds.APIBase != "https://proxy.example" {
		t.Errorf("profile settings were not carried through: %+v", creds)
	}
}

func TestResolveFallsBackToTheDefaultProfile(t *testing.T) {
	isolate(t)
	if err := SetProfile("first", Profile{}, "first-key"); err != nil {
		t.Fatal(err)
	}
	if err := SetProfile("second", Profile{}, "second-key"); err != nil {
		t.Fatal(err)
	}

	// The first profile created becomes the default and stays that way.
	creds, err := Resolve(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "first-key" {
		t.Errorf("api key = %q, want the default profile's key", creds.APIKey)
	}

	if err := UseProfile("second"); err != nil {
		t.Fatal(err)
	}
	creds, err = Resolve(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "second-key" {
		t.Errorf("api key = %q, want the newly selected default", creds.APIKey)
	}
}

func TestResolveNamesTheProfileThatDoesNotExist(t *testing.T) {
	isolate(t)
	if err := SetProfile("default", Profile{}, "key"); err != nil {
		t.Fatal(err)
	}

	_, err := Resolve(Options{Profile: "typo"})
	if err == nil || !strings.Contains(err.Error(), "typo") {
		t.Errorf("the error must quote the missing profile name, got: %v", err)
	}
}

func TestRemoveProfileClearsTheDefaultRatherThanPromotingAnother(t *testing.T) {
	isolate(t)
	if err := SetProfile("default", Profile{}, "a"); err != nil {
		t.Fatal(err)
	}
	if err := SetProfile("other", Profile{}, "b"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveProfile("default"); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultProfile != "" {
		t.Errorf("default_profile = %q; removing the default must not silently promote another account", cfg.DefaultProfile)
	}
	if _, err := Resolve(Options{}); err == nil {
		t.Error("expected resolution to fail loudly after the default was removed")
	}
}

func TestSecretsAndSettingsAreSeparateFilesWithTightModes(t *testing.T) {
	dir := isolate(t)
	if err := SetProfile("default", Profile{Model: "flash"}, "secret-key"); err != nil {
		t.Fatal(err)
	}

	settings, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(settings), "secret-key") {
		t.Error("config.toml must not contain the API key — it is the file people paste into support threads")
	}

	for _, name := range []string{"config.toml", "credentials.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", name, info.Mode().Perm())
		}
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("the config directory has mode %v, want 0700", info.Mode().Perm())
	}
}

func TestMaskKeyNeverRevealsTheKey(t *testing.T) {
	const key = "AIzaSyExampleKeyMaterial1234"
	masked := MaskKey(key)
	if strings.Contains(masked, key[:len(key)-4]) {
		t.Errorf("MaskKey leaked the key: %q", masked)
	}
	if !strings.HasSuffix(masked, key[len(key)-4:]) {
		t.Errorf("MaskKey = %q, want it to end with the last four characters", masked)
	}
	if MaskKey("") != "(none)" {
		t.Errorf("MaskKey(\"\") = %q, want (none)", MaskKey(""))
	}
}

func TestEnvAPIKeyAliasesAreAccepted(t *testing.T) {
	isolate(t)
	t.Setenv("GOOGLE_API_KEY", "alias-key")

	creds, err := Resolve(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if creds.APIKey != "alias-key" {
		t.Errorf("api key = %q, want the alias to be accepted", creds.APIKey)
	}
	if EnvAPIKeyName() != "GOOGLE_API_KEY" {
		t.Errorf("EnvAPIKeyName = %q, want GOOGLE_API_KEY", EnvAPIKeyName())
	}
}
