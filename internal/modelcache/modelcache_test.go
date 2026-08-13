package modelcache

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ideamans/gemini-image-recognize-cli/internal/gemini"
)

const testBase = "https://generativelanguage.googleapis.com"

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func listing(names ...string) Lister {
	return func(ctx context.Context) ([]gemini.Model, error) {
		models := make([]gemini.Model, 0, len(names))
		for _, name := range names {
			models = append(models, gemini.Model{
				Name:                       "models/" + name,
				SupportedGenerationMethods: []string{"generateContent"},
			})
		}
		return models, nil
	}
}

func failing(err error) Lister {
	return func(ctx context.Context) ([]gemini.Model, error) { return nil, err }
}

func TestResolveLeavesAConcreteModelAlone(t *testing.T) {
	isolate(t)
	calls := 0
	list := func(ctx context.Context) ([]gemini.Model, error) {
		calls++
		return nil, nil
	}

	got, err := Resolve(context.Background(), "gemini-3.1-flash-lite", Options{APIBase: testBase, List: list})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "gemini-3.1-flash-lite" || got.Source != SourceExplicit {
		t.Errorf("got %+v, want the pinned model used verbatim", got)
	}
	if calls != 0 {
		t.Error("pinning a model must not cost a model listing")
	}
}

func TestResolveDefaultsToFlash(t *testing.T) {
	isolate(t)
	got, err := Resolve(context.Background(), "", Options{
		APIBase: testBase,
		List:    listing("gemini-2.5-pro", "gemini-3.6-flash", "gemini-3.5-flash-lite"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "gemini-3.6-flash" {
		t.Errorf("model = %q, want the newest stable flash", got.Model)
	}
	if got.Source != SourceAPI {
		t.Errorf("source = %q, want api on the first resolution", got.Source)
	}
}

func TestResolveUsesTheCacheUntilTheTTLExpires(t *testing.T) {
	isolate(t)
	calls := 0
	counting := func(ctx context.Context) ([]gemini.Model, error) {
		calls++
		return listing("gemini-3.6-flash")(ctx)
	}
	options := Options{APIBase: testBase, TTL: time.Hour, List: counting}

	for range 3 {
		if _, err := Resolve(context.Background(), "flash", options); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Errorf("listed models %d times; a batch must pay for one listing, not one per image", calls)
	}

	// A zero TTL means everything is stale.
	options.TTL = time.Nanosecond
	if _, err := Resolve(context.Background(), "flash", options); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("an expired cache should have triggered a refetch, calls = %d", calls)
	}

	options.TTL = time.Hour
	options.Refresh = true
	if _, err := Resolve(context.Background(), "flash", options); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Errorf("--refresh-models must refetch even with a fresh cache, calls = %d", calls)
	}
}

func TestResolveFallsBackToAStaleCacheWhenTheAPIIsDown(t *testing.T) {
	isolate(t)
	if _, err := Resolve(context.Background(), "flash", Options{APIBase: testBase, List: listing("gemini-3.6-flash")}); err != nil {
		t.Fatal(err)
	}

	got, err := Resolve(context.Background(), "flash", Options{
		APIBase: testBase,
		TTL:     time.Nanosecond,
		List:    failing(errors.New("network is unreachable")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "gemini-3.6-flash" {
		t.Errorf("model = %q, want the cached answer", got.Model)
	}
	if got.Source != SourceStale {
		t.Errorf("source = %q, want stale-cache", got.Source)
	}
	if !strings.Contains(got.Warning, "network is unreachable") {
		t.Errorf("the warning must say why the list is old, got %q", got.Warning)
	}
}

func TestResolveFallsBackToBuiltInsWithNoCacheAtAll(t *testing.T) {
	isolate(t)
	got, err := Resolve(context.Background(), "flash", Options{
		APIBase: testBase,
		List:    failing(errors.New("HTTP 403")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != gemini.FallbackModels["flash"] {
		t.Errorf("model = %q, want the built-in fallback", got.Model)
	}
	if got.Source != SourceFallback || got.Warning == "" {
		t.Errorf("a fallback must announce itself: %+v", got)
	}
}

func TestResolveFillsInATierTheKeyCannotSee(t *testing.T) {
	isolate(t)
	// A key that can see flash but no stable pro at all.
	got, err := ResolveAll(context.Background(), Options{
		APIBase: testBase,
		List:    listing("gemini-3.6-flash", "gemini-3.1-pro-preview"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["pro"].Source != SourceFallback {
		t.Errorf("pro = %+v, want a fallback", got["pro"])
	}
	if got["flash"].Source != SourceAPI {
		t.Errorf("flash = %+v, want the fetched answer", got["flash"])
	}
}

func TestResolveIgnoresACacheFromADifferentEndpoint(t *testing.T) {
	isolate(t)
	if _, err := Resolve(context.Background(), "flash", Options{APIBase: "https://proxy.example", List: listing("gemini-2.5-flash")}); err != nil {
		t.Fatal(err)
	}

	got, err := Resolve(context.Background(), "flash", Options{APIBase: testBase, List: listing("gemini-3.6-flash")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "gemini-3.6-flash" {
		t.Errorf("model = %q; a cache built against another endpoint must not be reused", got.Model)
	}
}

func TestResolvePassesAnUnrecognisedNameStraightThrough(t *testing.T) {
	isolate(t)
	// Anything that is not one of the three tier names is a model id. This CLI
	// deliberately does not police the list: a model released this morning must
	// be usable from a binary built last month.
	got, err := Resolve(context.Background(), "gemini-9.9-flash-experimental", Options{APIBase: testBase, List: listing("gemini-3.6-flash")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "gemini-9.9-flash-experimental" || got.Source != SourceExplicit {
		t.Errorf("got %+v, want the name passed through untouched", got)
	}
}

func TestClearRemovesTheCache(t *testing.T) {
	isolate(t)
	if _, err := Resolve(context.Background(), "flash", Options{APIBase: testBase, List: listing("gemini-3.6-flash")}); err != nil {
		t.Fatal(err)
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	cache, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cache != nil {
		t.Error("the cache should be gone")
	}
	// Clearing twice is not an error.
	if err := Clear(); err != nil {
		t.Errorf("clearing an absent cache should be a no-op, got: %v", err)
	}
}
