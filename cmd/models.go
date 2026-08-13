package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/ideamans/gemini-image-recognize-cli/internal/gemini"
	"github.com/ideamans/gemini-image-recognize-cli/internal/modelcache"
)

var (
	modelsListAll    bool
	modelsListFormat string
	modelsResolveFmt string
)

var modelsCmd = &cobra.Command{
	Use:   "models",
	Short: "List the models this key can use, and resolve the pro/flash/flash-lite aliases",
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, args []string) error { return cmd.Help() },
}

var modelsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the models available to this API key",
	Long: `List the models the API key can see.

By default only models that support generateContent are listed, because those
are the only ones this CLI can use. This always calls the API; it does not read
the alias cache.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		creds, err := resolveCredentials()
		if err != nil {
			return err
		}
		models, err := newClient(creds).ListModels(cmd.Context())
		if err != nil {
			return err
		}

		filtered := make([]gemini.Model, 0, len(models))
		for _, model := range models {
			if modelsListAll || model.SupportsGenerateContent() {
				filtered = append(filtered, model)
			}
		}

		if modelsListFormat == "json" {
			return writeJSON(os.Stdout, filtered)
		}
		for _, model := range filtered {
			fmt.Printf("%-40s %s\n", model.ID(), model.DisplayName)
		}
		return nil
	},
}

var modelsResolveCmd = &cobra.Command{
	Use:   "resolve [alias]",
	Short: "Show the concrete model id an alias resolves to",
	Long: `Resolve pro / flash / flash-lite to the newest stable model of that tier.

Resolution reads the live model list and keeps the answer in
~/.config/gemini-image-recognize/cache/models.json for --model-cache-ttl (24h by
default), so a batch of a thousand images pays for one model listing rather than
a thousand.

Only plain released names are candidates: gemini-3.6-flash qualifies,
gemini-3-flash-preview and gemini-2.5-flash-image do not. A tier with no stable
model falls back to a built-in id and says so.

Pass a concrete id such as gemini-3.1-flash-lite to --model anywhere and it is
used verbatim, with no lookup at all.`,
	Example: `  gemini-image-recognize models resolve
  gemini-image-recognize models resolve flash --refresh-models`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		creds, err := resolveCredentials()
		if err != nil {
			return err
		}
		client := newClient(creds)
		resolved, err := modelcache.ResolveAll(cmd.Context(), modelOptions(client, creds.APIBase))
		if err != nil {
			return err
		}

		aliases := gemini.Aliases
		if len(args) == 1 {
			if !gemini.IsAlias(args[0]) {
				return fmt.Errorf("unknown alias %q (known: %v)", args[0], gemini.Aliases)
			}
			aliases = []string{args[0]}
		}

		type row struct {
			Alias     string    `json:"alias"`
			Model     string    `json:"model"`
			Source    string    `json:"source"`
			FetchedAt time.Time `json:"fetched_at,omitempty"`
			Warning   string    `json:"warning,omitempty"`
		}
		rows := make([]row, 0, len(aliases))
		for _, alias := range aliases {
			resolution, ok := resolved[alias]
			if !ok {
				continue
			}
			rows = append(rows, row{
				Alias:     alias,
				Model:     resolution.Model,
				Source:    string(resolution.Source),
				FetchedAt: resolution.FetchedAt,
				Warning:   resolution.Warning,
			})
		}

		if modelsResolveFmt == "json" {
			return writeJSON(os.Stdout, rows)
		}
		for _, r := range rows {
			age := ""
			if !r.FetchedAt.IsZero() {
				age = fmt.Sprintf(", %s old", time.Since(r.FetchedAt).Round(time.Minute))
			}
			fmt.Printf("%-11s %-28s (%s%s)\n", r.Alias, r.Model, r.Source, age)
			if r.Warning != "" {
				warn("warning: %s", r.Warning)
			}
		}
		return nil
	},
}

var modelsClearCacheCmd = &cobra.Command{
	Use:   "clear-cache",
	Short: "Delete the cached alias resolution",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if flagDryRun {
			fmt.Println("would delete the cached model resolution")
			return nil
		}
		if err := modelcache.Clear(); err != nil {
			return err
		}
		fmt.Println("cleared the cached model resolution")
		return nil
	},
}

func init() {
	modelsListCmd.Flags().BoolVar(&modelsListAll, "all", false, "include models that cannot be used for recognition")
	modelsListCmd.Flags().StringVar(&modelsListFormat, "format", "text", "output format: text, json")
	modelsResolveCmd.Flags().StringVar(&modelsResolveFmt, "format", "text", "output format: text, json")
	modelsCmd.AddCommand(modelsListCmd, modelsResolveCmd, modelsClearCacheCmd)
	rootCmd.AddCommand(modelsCmd)
}
