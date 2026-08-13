// Package modelcache turns a tier alias (pro / flash / flash-lite) into a
// concrete model id, and remembers the answer.
//
// Google ships new Gemini versions faster than this CLI is released, so the
// alias is resolved from the live model list rather than from a table baked
// into the binary. Doing that on every invocation would add a round trip to
// every image, so the answer is cached for a day.
package modelcache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ideamans/gemini-image-recognize-cli/internal/config"
	"github.com/ideamans/gemini-image-recognize-cli/internal/gemini"
)

// Cache is the on-disk record of the last successful model listing.
type Cache struct {
	FetchedAt time.Time         `json:"fetched_at"`
	APIBase   string            `json:"api_base"`
	Aliases   map[string]string `json:"aliases"`
	Models    []string          `json:"models"`
}

// Age is how long ago the model list was fetched.
func (c *Cache) Age() time.Duration { return time.Since(c.FetchedAt) }

// Lister fetches the model list. It is a function so that the resolver can be
// tested without a network, and so that this package does not have to know how
// a client is built.
type Lister func(ctx context.Context) ([]gemini.Model, error)

// Options controls a resolution.
type Options struct {
	APIBase string
	TTL     time.Duration
	// Refresh forces a fetch even when the cache is fresh.
	Refresh bool
	List    Lister
}

// Source records how a model id was arrived at, so that `models resolve` and
// `--format json` can say whether the answer came off the network or out of a
// stale file.
type Source string

const (
	SourceExplicit Source = "explicit" // the caller named a concrete model
	SourceCache    Source = "cache"
	SourceAPI      Source = "api"
	SourceStale    Source = "stale-cache"
	SourceFallback Source = "fallback"
)

// Resolution is the outcome of resolving one alias.
type Resolution struct {
	Alias     string    `json:"alias,omitempty"`
	Model     string    `json:"model"`
	Source    Source    `json:"source"`
	FetchedAt time.Time `json:"fetched_at,omitempty"`
	// Warning is a human-readable note for stderr. It is never empty when the
	// answer might be wrong.
	Warning string `json:"warning,omitempty"`
}

// Resolve turns a model reference into a concrete model id. A reference that is
// not an alias is returned unchanged — pinning `gemini-3.1-flash-lite` must
// never be second-guessed by this package.
func Resolve(ctx context.Context, model string, opts Options) (*Resolution, error) {
	model = gemini.NormalizeModel(model)
	if model == "" {
		model = config.DefaultModel
	}
	if !gemini.IsAlias(model) {
		return &Resolution{Model: model, Source: SourceExplicit}, nil
	}

	all, err := ResolveAll(ctx, opts)
	if err != nil {
		return nil, err
	}
	resolution, ok := all[model]
	if !ok {
		return nil, fmt.Errorf("unknown model alias %q (known: %v)", model, gemini.Aliases)
	}
	return resolution, nil
}

// ResolveAll resolves every alias in one pass, which is what `models resolve`
// and `auth status` print.
func ResolveAll(ctx context.Context, opts Options) (map[string]*Resolution, error) {
	if opts.TTL <= 0 {
		opts.TTL = config.DefaultModelCacheTTL
	}

	cached, _ := Load()
	usable := cached != nil && cached.APIBase == opts.APIBase && len(cached.Aliases) > 0

	if !opts.Refresh && usable && cached.Age() < opts.TTL {
		return fromCache(cached, SourceCache, ""), nil
	}

	if opts.List == nil {
		return nil, errors.New("no way to fetch the model list")
	}
	models, err := opts.List(ctx)
	if err != nil {
		if usable {
			warning := fmt.Sprintf("could not refresh the model list (%v); using the cached one from %s ago", err, cached.Age().Round(time.Minute))
			return fromCache(cached, SourceStale, warning), nil
		}
		warning := fmt.Sprintf("could not fetch the model list (%v); falling back to built-in model ids, which may be out of date", err)
		return fallback(warning), nil
	}

	aliases := gemini.ResolveAliases(models)
	if len(aliases) == 0 {
		return fallback("the model list contained no stable pro/flash/flash-lite model; falling back to built-in model ids"), nil
	}

	fresh := &Cache{
		FetchedAt: time.Now(),
		APIBase:   opts.APIBase,
		Aliases:   aliases,
		Models:    modelIDs(models),
	}
	// A cache that cannot be written is not worth failing a recognition over.
	_ = fresh.Save()

	resolved := fromCache(fresh, SourceAPI, "")
	for _, alias := range gemini.Aliases {
		if _, ok := resolved[alias]; !ok {
			resolved[alias] = &Resolution{
				Alias:   alias,
				Model:   gemini.FallbackModels[alias],
				Source:  SourceFallback,
				Warning: fmt.Sprintf("no stable %q model is visible to this API key; using the built-in %s", alias, gemini.FallbackModels[alias]),
			}
		}
	}
	return resolved, nil
}

func fromCache(cache *Cache, source Source, warning string) map[string]*Resolution {
	out := make(map[string]*Resolution, len(cache.Aliases))
	for alias, model := range cache.Aliases {
		out[alias] = &Resolution{
			Alias:     alias,
			Model:     model,
			Source:    source,
			FetchedAt: cache.FetchedAt,
			Warning:   warning,
		}
	}
	return out
}

func fallback(warning string) map[string]*Resolution {
	out := make(map[string]*Resolution, len(gemini.FallbackModels))
	for alias, model := range gemini.FallbackModels {
		out[alias] = &Resolution{Alias: alias, Model: model, Source: SourceFallback, Warning: warning}
	}
	return out
}

func modelIDs(models []gemini.Model) []string {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.ID())
	}
	return ids
}

// Load reads the cache. A missing cache is (nil, nil), not an error.
func Load() (*Cache, error) {
	path, err := config.CachePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cache Cache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &cache, nil
}

// Save writes the cache.
func (c *Cache) Save() error {
	path, err := config.CachePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

// Clear removes the cache file.
func Clear() error {
	path, err := config.CachePath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
