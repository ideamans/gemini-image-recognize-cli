package gemini

import "testing"

// liveModelList is a real ListModels response, trimmed to names. The point of
// testing against it rather than a tidy fixture is that the awkward entries —
// -preview, -image, -tts, -latest, and flash-lite looking like flash — are all
// really there.
var liveModelList = []string{
	"gemini-2.5-computer-use-preview-10-2025",
	"gemini-2.5-flash",
	"gemini-2.5-flash-image",
	"gemini-2.5-flash-lite",
	"gemini-2.5-flash-preview-tts",
	"gemini-2.5-pro",
	"gemini-2.5-pro-preview-tts",
	"gemini-3-flash-preview",
	"gemini-3-pro-image",
	"gemini-3.1-flash-image",
	"gemini-3.1-flash-lite",
	"gemini-3.1-flash-lite-image",
	"gemini-3.1-flash-lite-preview",
	"gemini-3.1-pro-preview",
	"gemini-3.5-flash",
	"gemini-3.5-flash-lite",
	"gemini-3.6-flash",
	"gemini-flash-latest",
	"gemini-flash-lite-latest",
	"gemini-pro-latest",
	"gemma-4-31b-it",
}

func modelsFrom(names []string) []Model {
	models := make([]Model, 0, len(names))
	for _, name := range names {
		models = append(models, Model{
			Name:                       "models/" + name,
			SupportedGenerationMethods: []string{"generateContent"},
		})
	}
	return models
}

func TestResolveAliasesPicksNewestStable(t *testing.T) {
	got := ResolveAliases(modelsFrom(liveModelList))

	want := map[string]string{
		"flash":      "gemini-3.6-flash",
		"flash-lite": "gemini-3.5-flash-lite",
		"pro":        "gemini-2.5-pro", // 3.x pro is preview-only in this list
	}
	for alias, expected := range want {
		if got[alias] != expected {
			t.Errorf("alias %q resolved to %q, want %q", alias, got[alias], expected)
		}
	}
	if len(got) != len(want) {
		t.Errorf("resolved %d aliases, want %d: %v", len(got), len(want), got)
	}
}

func TestResolveAliasesIgnoresModelsThatCannotGenerate(t *testing.T) {
	models := []Model{
		{Name: "models/gemini-3.6-flash", SupportedGenerationMethods: []string{"embedContent"}},
		{Name: "models/gemini-2.5-flash", SupportedGenerationMethods: []string{"generateContent"}},
	}
	if got := ResolveAliases(models)["flash"]; got != "gemini-2.5-flash" {
		t.Errorf("flash resolved to %q, want gemini-2.5-flash", got)
	}
}

func TestResolveAliasesEmptyWhenNothingStable(t *testing.T) {
	models := modelsFrom([]string{"gemini-3-flash-preview", "gemini-flash-latest"})
	if got := ResolveAliases(models); len(got) != 0 {
		t.Errorf("expected no aliases, got %v", got)
	}
}

func TestCompareVersionsIsNumeric(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"3.6", "3.5", 1},
		{"3.10", "3.9", 1}, // string comparison would get this backwards
		{"3", "2.5", 1},
		{"2.5", "2.5", 0},
		{"2.5", "3", -1},
	}
	for _, c := range cases {
		if got := compareVersions(parseVersion(c.a), parseVersion(c.b)); got != c.want {
			t.Errorf("compareVersions(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestNormalizeModel(t *testing.T) {
	cases := map[string]string{
		"models/gemini-2.5-flash": "gemini-2.5-flash",
		" flash ":                 "flash",
		"gemini-2.5-flash":        "gemini-2.5-flash",
	}
	for in, want := range cases {
		if got := NormalizeModel(in); got != want {
			t.Errorf("NormalizeModel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsAlias(t *testing.T) {
	if !IsAlias("flash-lite") {
		t.Error("flash-lite should be an alias")
	}
	if IsAlias("gemini-3.1-flash-lite") {
		t.Error("a concrete model id must not be treated as an alias")
	}
}
