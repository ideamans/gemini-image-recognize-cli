// Package cmd is the command tree. Commands parse flags and format output;
// building requests is the job of internal/gemini.
package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
)

// PluginVersion is the released version of this CLI. It is also the version
// recorded in plugins/gemini-image-recognize-cli/.claude-plugin/plugin.json — a
// test enforces that the two agree, and the release workflow enforces that both
// agree with the git tag. Bump it in the same commit as the tag.
const PluginVersion = "0.1.0"

var (
	flagProfile       string
	flagAPIKey        string
	flagAPIBase       string
	flagTimeout       time.Duration
	flagRetries       int
	flagModelCacheTTL time.Duration
	flagRefreshModels bool
	flagDryRun        bool
)

var rootCmd = &cobra.Command{
	Use:   "gemini-image-recognize",
	Short: "Describe images with Gemini, for text search indexes and batch pipelines",
	Long: `Describe images with Google's Gemini models.

Reads an image, shrinks it to fit a byte ceiling, sends it to Gemini and writes
the description to stdout. Non-interactive by design: it is meant to be called
per image from a loop, or handed a directory's worth of files at once.

  gemini-image-recognize recognize photo.jpg
  gemini-image-recognize recognize *.png --format jsonl > index.jsonl

Credentials resolve flag > environment (GEMINI_API_KEY) > profile.`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Root returns the assembled command tree without executing it, so that the
// catalog generator works from the same definition main dispatches on.
func Root() *cobra.Command { return rootCmd }

// Execute runs the CLI. Errors go to stderr with an "Error:" prefix and exit 1.
func Execute(version string) {
	rootCmd.Version = version
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func init() {
	pf := rootCmd.PersistentFlags()
	pf.StringVar(&flagAPIKey, "api-key", "", "Gemini API key (env: GEMINI_API_KEY)")
	pf.StringVar(&flagProfile, "profile", "", "stored profile to use (env: GEMINI_IMAGE_RECOGNIZE_PROFILE)")
	pf.StringVar(&flagAPIBase, "api-base", "", "Gemini API base URL (env: GEMINI_API_BASE)")
	pf.DurationVar(&flagTimeout, "timeout", 120*time.Second, "timeout for a single HTTP attempt")
	pf.IntVar(&flagRetries, "retries", 4, "retries after the first attempt, for HTTP 429 and 5xx")
	pf.DurationVar(&flagModelCacheTTL, "model-cache-ttl", 24*time.Hour, "how long a resolved model alias is reused before the model list is fetched again")
	pf.BoolVar(&flagRefreshModels, "refresh-models", false, "fetch the model list now instead of using the cached resolution")
	pf.BoolVar(&flagDryRun, "dry-run", false, "report what would happen and change nothing; no API call is made and no file is written")
}
