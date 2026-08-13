package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/ideamans/gemini-image-recognize-cli/internal/config"
)

var profilesFormat string

var profilesCmd = &cobra.Command{
	Use:   "profiles",
	Short: "List and switch stored credential profiles",
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, args []string) error { return cmd.Help() },
}

var profilesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List stored profiles, marking the default",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		names := cfg.ProfileNames()

		if profilesFormat == "json" {
			type entry struct {
				Name    string `json:"name"`
				Default bool   `json:"default"`
				Model   string `json:"model,omitempty"`
				APIBase string `json:"api_base,omitempty"`
			}
			entries := make([]entry, 0, len(names))
			for _, name := range names {
				profile := cfg.Profiles[name]
				entries = append(entries, entry{
					Name:    name,
					Default: name == cfg.DefaultProfile,
					Model:   profile.Model,
					APIBase: profile.APIBase,
				})
			}
			return writeJSON(os.Stdout, entries)
		}

		if len(names) == 0 {
			path, _ := config.FilePath()
			fmt.Printf("no profiles in %s\n", path)
			fmt.Println("that is fine: GEMINI_API_KEY in the environment is all this CLI needs")
			return nil
		}
		for _, name := range names {
			marker := " "
			if name == cfg.DefaultProfile {
				marker = "*"
			}
			profile := cfg.Profiles[name]
			line := fmt.Sprintf("%s %s", marker, name)
			if profile.Model != "" {
				line += fmt.Sprintf("  model=%s", profile.Model)
			}
			if profile.APIBase != "" {
				line += fmt.Sprintf("  api_base=%s", profile.APIBase)
			}
			fmt.Println(line)
		}
		return nil
	},
}

var profilesUseCmd = &cobra.Command{
	Use:   "use <name>",
	Short: "Make a profile the default",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if flagDryRun {
			fmt.Printf("would set default_profile to %q\n", args[0])
			return nil
		}
		if err := config.UseProfile(args[0]); err != nil {
			return err
		}
		fmt.Printf("default profile is now %q\n", args[0])
		if name := config.EnvAPIKeyName(); name != "" {
			warn("note: %s is set in this environment and takes precedence over every profile", name)
		}
		return nil
	},
}

var profilesRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Delete a profile and its stored API key",
	Long: `Delete a profile from config.toml and its key from credentials.json.

Removing the default profile clears default_profile rather than promoting
another one, so that the next command fails loudly instead of quietly spending
someone else's quota.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if flagDryRun {
			fmt.Printf("would remove profile %q and its stored API key\n", args[0])
			return nil
		}
		if err := config.RemoveProfile(args[0]); err != nil {
			return err
		}
		fmt.Printf("removed profile %q\n", args[0])
		return nil
	},
}

func init() {
	profilesListCmd.Flags().StringVar(&profilesFormat, "format", "text", "output format: text, json")
	profilesCmd.AddCommand(profilesListCmd, profilesUseCmd, profilesRemoveCmd)
	rootCmd.AddCommand(profilesCmd)
}
