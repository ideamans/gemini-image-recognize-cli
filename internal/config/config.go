// Package config resolves credentials and settings for the CLI.
//
// Two files live side by side under ~/.config/gemini-image-recognize/:
// config.toml holds everything that is safe to paste into a support thread
// (profile names, the default model, the API base), and credentials.json holds
// the API keys. Splitting them is what makes "show me your config" a safe
// request.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const dirName = "gemini-image-recognize"

// DefaultAPIBase is the Gemini API endpoint used when nothing overrides it.
const DefaultAPIBase = "https://generativelanguage.googleapis.com"

// DefaultModel is the model alias used when neither a flag, the environment nor
// the profile names one.
const DefaultModel = "flash"

// DefaultModelCacheTTL is how long a resolved alias -> model id mapping is
// reused before the model list is fetched again.
const DefaultModelCacheTTL = 24 * time.Hour

// APIKeyEnvNames are read in order, newest name first. GEMINI_API_KEY is the
// canonical one and the only name error messages mention; the rest are accepted
// quietly because they are already in people's shells.
var APIKeyEnvNames = []string{
	"GEMINI_API_KEY",
	"GOOGLE_API_KEY",
	"GOOGLE_GENERATIVE_AI_API_KEY",
	"GEMINI_IMAGE_RECOGNIZE_API_KEY",
}

// Profile is a named set of settings. The API key for a profile is not stored
// here; it lives in credentials.json.
type Profile struct {
	// Model is the default model for this profile: an alias (pro, flash,
	// flash-lite) or a concrete id such as gemini-3.1-flash-lite.
	Model string `toml:"model,omitempty"`
	// APIBase overrides the Gemini endpoint, for a proxy or a regional host.
	APIBase string `toml:"api_base,omitempty"`
}

// Config is the contents of config.toml.
type Config struct {
	DefaultProfile string             `toml:"default_profile,omitempty"`
	Profiles       map[string]Profile `toml:"profiles,omitempty"`
}

// credentials is the contents of credentials.json (mode 0600).
type credentials struct {
	Profiles map[string]credential `json:"profiles"`
}

type credential struct {
	APIKey string `json:"api_key"`
}

// Dir returns the configuration directory, honouring XDG_CONFIG_HOME.
func Dir() (string, error) {
	if base := os.Getenv("XDG_CONFIG_HOME"); base != "" {
		return filepath.Join(base, dirName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", dirName), nil
}

// FilePath is the path of config.toml.
func FilePath() (string, error) { return inDir("config.toml") }

// CredentialsPath is the path of credentials.json.
func CredentialsPath() (string, error) { return inDir("credentials.json") }

// CachePath is the path of the model resolution cache.
func CachePath() (string, error) { return inDir(filepath.Join("cache", "models.json")) }

func inDir(name string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// Load reads config.toml. A missing file is an empty config, not an error.
func Load() (*Config, error) {
	path, err := FilePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{Profiles: map[string]Profile{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	return &cfg, nil
}

// Save writes config.toml, creating the directory 0700 and the file 0600.
func (c *Config) Save() error {
	path, err := FilePath()
	if err != nil {
		return err
	}
	data, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	return writeSecure(path, data)
}

// ProfileNames returns the configured profile names, sorted so that output is
// deterministic.
func (c *Config) ProfileNames() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func loadCredentials() (*credentials, error) {
	path, err := CredentialsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &credentials{Profiles: map[string]credential{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var creds credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if creds.Profiles == nil {
		creds.Profiles = map[string]credential{}
	}
	return &creds, nil
}

func (c *credentials) save() error {
	path, err := CredentialsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeSecure(path, append(data, '\n'))
}

func writeSecure(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// SetProfile creates or replaces a profile and its API key, and makes it the
// default when no default is set yet.
func SetProfile(name string, profile Profile, apiKey string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	cfg.Profiles[name] = profile
	if cfg.DefaultProfile == "" {
		cfg.DefaultProfile = name
	}
	if err := cfg.Save(); err != nil {
		return err
	}

	creds, err := loadCredentials()
	if err != nil {
		return err
	}
	creds.Profiles[name] = credential{APIKey: apiKey}
	return creds.save()
}

// RemoveProfile deletes a profile and its API key. Removing the default profile
// clears default_profile rather than picking a replacement, so that the next
// command fails loudly instead of silently using someone else's key.
func RemoveProfile(name string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	if _, ok := cfg.Profiles[name]; !ok {
		return fmt.Errorf("profile %q is not configured", name)
	}
	delete(cfg.Profiles, name)
	if cfg.DefaultProfile == name {
		cfg.DefaultProfile = ""
	}
	if err := cfg.Save(); err != nil {
		return err
	}

	creds, err := loadCredentials()
	if err != nil {
		return err
	}
	delete(creds.Profiles, name)
	return creds.save()
}

// UseProfile sets default_profile.
func UseProfile(name string) error {
	cfg, err := Load()
	if err != nil {
		return err
	}
	if _, ok := cfg.Profiles[name]; !ok {
		return fmt.Errorf("profile %q is not configured; run \"gemini-image-recognize configure --profile %s --api-key <KEY>\" first", name, name)
	}
	cfg.DefaultProfile = name
	return cfg.Save()
}

// Credentials is a fully resolved set of credentials plus the settings that
// travel with them.
type Credentials struct {
	// Source is "env" or "profile:<name>". Printing it is what lets an agent
	// say which account it is about to spend money on.
	Source  string
	Profile string
	APIKey  string
	APIBase string
	// Model is the profile's default model, empty unless a profile supplied one.
	Model string
}

// Options are the command-line values that take part in resolution.
type Options struct {
	APIKey  string
	Profile string
	APIBase string
}

// Resolve applies the house precedence: flag, then environment, then the
// profile.
//
// The environment beating every profile is not a detail — it is what lets the
// same binary work on a laptop with five profiles and on a CI runner with none.
func Resolve(o Options) (*Credentials, error) {
	base := firstNonEmpty(o.APIBase, os.Getenv("GEMINI_IMAGE_RECOGNIZE_API_BASE"), os.Getenv("GEMINI_API_BASE"))

	if key := firstNonEmpty(o.APIKey, envAPIKey()); key != "" {
		return &Credentials{
			Source:  "env",
			APIKey:  key,
			APIBase: firstNonEmpty(base, DefaultAPIBase),
			Model:   os.Getenv("GEMINI_IMAGE_RECOGNIZE_MODEL"),
		}, nil
	}

	cfg, err := Load()
	if err != nil {
		return nil, err
	}
	name := firstNonEmpty(o.Profile, os.Getenv("GEMINI_IMAGE_RECOGNIZE_PROFILE"), cfg.DefaultProfile)
	if name == "" {
		return nil, errors.New(`no API key found: set GEMINI_API_KEY, or run "gemini-image-recognize configure --api-key <KEY>" to store one` +
			"\nget a key at https://aistudio.google.com/apikey")
	}
	profile, ok := cfg.Profiles[name]
	if !ok {
		path, _ := FilePath()
		return nil, fmt.Errorf("profile %q not found in %s (configured: %s)", name, path, strings.Join(cfg.ProfileNames(), ", "))
	}
	creds, err := loadCredentials()
	if err != nil {
		return nil, err
	}
	key := creds.Profiles[name].APIKey
	if key == "" {
		path, _ := CredentialsPath()
		return nil, fmt.Errorf("profile %q has no API key in %s; run \"gemini-image-recognize configure --profile %s --api-key <KEY>\"", name, path, name)
	}
	return &Credentials{
		Source:  "profile:" + name,
		Profile: name,
		APIKey:  key,
		APIBase: firstNonEmpty(base, profile.APIBase, DefaultAPIBase),
		Model:   firstNonEmpty(os.Getenv("GEMINI_IMAGE_RECOGNIZE_MODEL"), profile.Model),
	}, nil
}

// envAPIKey returns the first API key present in the environment, and the name
// it came from is deliberately not reported — only the canonical name appears
// in error messages.
func envAPIKey() string {
	for _, name := range APIKeyEnvNames {
		if v := os.Getenv(name); v != "" {
			return v
		}
	}
	return ""
}

// EnvAPIKeyName returns the environment variable that supplied the key, or ""
// when none did. `auth status` uses it to explain where the key came from.
func EnvAPIKeyName() string {
	for _, name := range APIKeyEnvNames {
		if os.Getenv(name) != "" {
			return name
		}
	}
	return ""
}

// MaskKey renders an API key for display. It never returns more than the last
// four characters — a key must not be reconstructable from a log or a
// transcript.
func MaskKey(key string) string {
	if key == "" {
		return "(none)"
	}
	if len(key) <= 4 {
		return strings.Repeat("*", len(key))
	}
	return strings.Repeat("*", 8) + key[len(key)-4:]
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
