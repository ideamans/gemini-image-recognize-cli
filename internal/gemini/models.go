package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Aliases are the tier names the CLI resolves to a concrete model id, in the
// order they are printed.
var Aliases = []string{"pro", "flash", "flash-lite"}

// FallbackModels are used only when the model list cannot be fetched and no
// cache exists. They are deliberately conservative: an old-but-real model id
// beats guessing at a newer one that may not exist for this key.
var FallbackModels = map[string]string{
	"pro":        "gemini-2.5-pro",
	"flash":      "gemini-2.5-flash",
	"flash-lite": "gemini-2.5-flash-lite",
}

// Model is one entry of the ListModels response.
type Model struct {
	Name                       string   `json:"name"`
	DisplayName                string   `json:"displayName"`
	Description                string   `json:"description"`
	InputTokenLimit            int      `json:"inputTokenLimit"`
	OutputTokenLimit           int      `json:"outputTokenLimit"`
	SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
}

// ID is the model name without the "models/" prefix.
func (m Model) ID() string { return strings.TrimPrefix(m.Name, "models/") }

// SupportsGenerateContent reports whether the model can be used for
// recognition at all.
func (m Model) SupportsGenerateContent() bool {
	for _, method := range m.SupportedGenerationMethods {
		if method == "generateContent" {
			return true
		}
	}
	return false
}

// ListModels returns every model visible to the key, following pagination.
func (c *Client) ListModels(ctx context.Context) ([]Model, error) {
	var all []Model
	pageToken := ""
	for {
		query := url.Values{"pageSize": {"200"}}
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		data, err := c.Do(ctx, "GET", "/v1beta/models", query, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			Models        []Model `json:"models"`
			NextPageToken string  `json:"nextPageToken"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("parse model list: %w", err)
		}
		all = append(all, page.Models...)
		if page.NextPageToken == "" || page.NextPageToken == pageToken {
			break
		}
		pageToken = page.NextPageToken
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all, nil
}

// stableModel matches only the plain, released form of a tier:
// gemini-3.6-flash, gemini-2.5-pro, gemini-3.5-flash-lite. Anything carrying a
// further suffix — -preview, -image, -tts, -latest, -001 — is excluded, which
// is what keeps `flash` from resolving to a preview build and keeps
// `gemini-2.5-flash-lite` out of the `flash` tier.
var stableModel = regexp.MustCompile(`^gemini-(\d+(?:\.\d+)*)-(pro|flash|flash-lite)$`)

// ResolveAliases picks the highest stable version for each tier. Models the key
// cannot use for generateContent are ignored. Tiers with no stable model are
// absent from the result rather than guessed at.
func ResolveAliases(models []Model) map[string]string {
	best := map[string]string{}
	bestVersion := map[string][]int{}

	for _, m := range models {
		if !m.SupportsGenerateContent() {
			continue
		}
		match := stableModel.FindStringSubmatch(m.ID())
		if match == nil {
			continue
		}
		version := parseVersion(match[1])
		tier := match[2]
		if current, ok := bestVersion[tier]; !ok || compareVersions(version, current) > 0 {
			best[tier] = m.ID()
			bestVersion[tier] = version
		}
	}
	return best
}

// NormalizeModel turns a user-supplied model reference into a bare model id.
// Aliases are left alone; only the "models/" prefix is stripped.
func NormalizeModel(model string) string {
	return strings.TrimPrefix(strings.TrimSpace(model), "models/")
}

// IsAlias reports whether the value is one of the tier names rather than a
// concrete model id.
func IsAlias(model string) bool {
	for _, alias := range Aliases {
		if model == alias {
			return true
		}
	}
	return false
}

func parseVersion(s string) []int {
	parts := strings.Split(s, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// compareVersions compares dotted numeric versions component by component, so
// that 3.6 beats 3.5 and 3 beats 2.5 — plain string comparison gets both wrong.
func compareVersions(a, b []int) int {
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}
