package cmd

import (
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/spf13/cobra"

	"github.com/ideamans/gemini-image-recognize-cli/internal/config"
	"github.com/ideamans/gemini-image-recognize-cli/internal/gemini"
	"github.com/ideamans/gemini-image-recognize-cli/internal/modelcache"
)

var (
	authStatusFormat  string
	authStatusOffline bool
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Inspect the credentials this CLI would use",
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, args []string) error { return cmd.Help() },
}

// authStatusReport is the JSON shape of `auth status`.
type authStatusReport struct {
	OK          bool              `json:"ok"`
	Source      string            `json:"source,omitempty"`
	Profile     string            `json:"profile,omitempty"`
	APIKey      string            `json:"api_key,omitempty"`
	APIBase     string            `json:"api_base,omitempty"`
	ConfigDir   string            `json:"config_dir"`
	Profiles    []string          `json:"profiles"`
	Default     string            `json:"default_profile,omitempty"`
	Model       string            `json:"default_model,omitempty"`
	Models      map[string]string `json:"resolved_models,omitempty"`
	ModelSource string            `json:"model_source,omitempty"`
	Verified    bool              `json:"verified"`
	Error       string            `json:"error,omitempty"`
}

var authStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show which key would be used, and check that it works",
	Long: `Report the credentials that would be used, where they came from, and whether
they actually work.

Unless --offline is given this calls ListModels, which is free and is the
cheapest proof that the key is valid. It exits non-zero when there is no usable
credential, so it can gate a script.

It never prints the key: only the last four characters.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		report := authStatusReport{}
		report.ConfigDir, _ = config.Dir()

		if cfg, err := config.Load(); err == nil {
			report.Profiles = cfg.ProfileNames()
			report.Default = cfg.DefaultProfile
		}
		if report.Profiles == nil {
			report.Profiles = []string{}
		}

		creds, err := resolveCredentials()
		if err != nil {
			report.Error = err.Error()
			if authStatusFormat == "json" {
				if writeErr := writeJSON(os.Stdout, report); writeErr != nil {
					return writeErr
				}
			} else {
				printAuthStatus(report)
			}
			return errors.New("no usable credentials")
		}

		report.Source = creds.Source
		report.Profile = creds.Profile
		report.APIKey = config.MaskKey(creds.APIKey)
		report.APIBase = creds.APIBase
		report.Model = defaultModelReference(creds)

		if !authStatusOffline {
			client := newClient(creds)
			resolved, resolveErr := modelcache.ResolveAll(cmd.Context(), modelOptions(client, creds.APIBase))
			if resolveErr != nil {
				report.Error = resolveErr.Error()
			} else {
				report.Models = map[string]string{}
				// Iterate the alias list rather than the map so that
				// model_source is the same value on every run.
				for _, alias := range gemini.Aliases {
					resolution, ok := resolved[alias]
					if !ok {
						continue
					}
					report.Models[alias] = resolution.Model
					report.ModelSource = string(resolution.Source)
					if resolution.Warning != "" {
						report.Error = resolution.Warning
					}
				}
				report.Verified = report.ModelSource == string(modelcache.SourceAPI) ||
					report.ModelSource == string(modelcache.SourceCache)
			}
		}
		report.OK = report.Error == ""

		if authStatusFormat == "json" {
			if err := writeJSON(os.Stdout, report); err != nil {
				return err
			}
		} else {
			printAuthStatus(report)
		}
		if !report.OK {
			return errors.New("the credentials could not be verified")
		}
		return nil
	},
}

func printAuthStatus(report authStatusReport) {
	if report.Source == "" {
		fmt.Println("credentials:      none")
		fmt.Printf("config directory: %s\n", report.ConfigDir)
		fmt.Println()
		fmt.Println("Set one of these and try again:")
		fmt.Println("  export GEMINI_API_KEY=<key>                      # wins over every profile")
		fmt.Println("  gemini-image-recognize configure --key-file <path>   # stores a profile")
		fmt.Println("Get a key at https://aistudio.google.com/apikey")
		return
	}

	fmt.Printf("credentials:      %s\n", report.Source)
	if report.Source == "env" {
		if name := config.EnvAPIKeyName(); name != "" && flagAPIKey == "" {
			fmt.Printf("environment:      %s\n", name)
		}
	}
	fmt.Printf("api key:          %s\n", report.APIKey)
	fmt.Printf("api base:         %s\n", report.APIBase)
	fmt.Printf("config directory: %s\n", report.ConfigDir)
	if len(report.Profiles) == 0 {
		fmt.Println("profiles:         (none)")
	} else {
		fmt.Printf("profiles:         %s\n", joinProfiles(report.Profiles, report.Default))
	}
	fmt.Printf("default model:    %s\n", report.Model)
	if len(report.Models) > 0 {
		aliases := make([]string, 0, len(report.Models))
		for alias := range report.Models {
			aliases = append(aliases, alias)
		}
		sort.Strings(aliases)
		for _, alias := range aliases {
			fmt.Printf("  %-11s %s\n", alias, report.Models[alias])
		}
		fmt.Printf("model list:       %s\n", report.ModelSource)
	}
	if report.Verified {
		fmt.Println("verified:         yes (the API accepted the key)")
	} else if report.Error != "" {
		fmt.Printf("verified:         no\n")
		fmt.Fprintf(os.Stderr, "Error: %s\n", report.Error)
	}
}

func joinProfiles(names []string, defaultName string) string {
	out := ""
	for i, name := range names {
		if i > 0 {
			out += ", "
		}
		out += name
		if name == defaultName {
			out += "*"
		}
	}
	return out
}

// defaultModelReference is the model reference that would be used with no
// --model flag: the environment or profile value, else the built-in default.
func defaultModelReference(creds *config.Credentials) string {
	model := gemini.NormalizeModel(creds.Model)
	if model == "" {
		return config.DefaultModel + " (built-in default)"
	}
	return model
}

func init() {
	authStatusCmd.Flags().StringVar(&authStatusFormat, "format", "text", "output format: text, json")
	authStatusCmd.Flags().BoolVar(&authStatusOffline, "offline", false, "do not call the API; report only what is configured")
	authCmd.AddCommand(authStatusCmd)
	rootCmd.AddCommand(authCmd)
}
