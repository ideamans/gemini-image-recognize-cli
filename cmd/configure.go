package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ideamans/gemini-image-recognize-cli/internal/config"
)

var (
	configureKeyFile string
	configureModel   string
)

var configureCmd = &cobra.Command{
	Use:   "configure",
	Short: "Store an API key as a named profile",
	Long: `Store a Gemini API key under ~/.config/gemini-image-recognize/.

The key goes into credentials.json (mode 0600); everything else goes into
config.toml, which is safe to share. The first profile created becomes the
default. --profile names the profile being written, defaulting to "default".

Nothing here is required to use the CLI: GEMINI_API_KEY in the environment beats
every profile and needs no setup at all. Profiles exist for holding several keys
on one machine.

Get a key at https://aistudio.google.com/apikey`,
	Example: `  # read the key from a file rather than the command line
  gemini-image-recognize configure --key-file ~/gemini.key

  # a second account, pinned to a cheaper tier
  gemini-image-recognize configure --profile client-a --key-file key.txt --model flash-lite`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		name := flagProfile
		if name == "" {
			name = "default"
		}

		key, err := configureKey()
		if err != nil {
			return err
		}

		profile := config.Profile{Model: configureModel, APIBase: flagAPIBase}
		path, _ := config.FilePath()

		if flagDryRun {
			fmt.Printf("would write profile %q to %s (api key %s)\n", name, path, config.MaskKey(key))
			return nil
		}
		if err := config.SetProfile(name, profile, key); err != nil {
			return err
		}

		cfg, err := config.Load()
		if err != nil {
			return err
		}
		fmt.Printf("saved profile %q (api key %s) to %s\n", name, config.MaskKey(key), path)
		if cfg.DefaultProfile == name {
			fmt.Printf("%q is the default profile\n", name)
		} else {
			fmt.Printf("the default profile is still %q; run \"gemini-image-recognize profiles use %s\" to switch\n", cfg.DefaultProfile, name)
		}
		if config.EnvAPIKeyName() != "" {
			warn("note: %s is set in this environment and takes precedence over every profile", config.EnvAPIKeyName())
		}
		return nil
	},
}

// configureKey reads the key from --key-file in preference to --api-key. A key
// on the command line lands in shell history and in the process list, so the
// file is the documented route and the inline flag is the convenience.
func configureKey() (string, error) {
	if configureKeyFile != "" {
		if flagAPIKey != "" {
			return "", errors.New("give either --api-key or --key-file, not both")
		}
		data, err := os.ReadFile(configureKeyFile)
		if err != nil {
			return "", fmt.Errorf("read --key-file: %w", err)
		}
		key := strings.TrimSpace(string(data))
		if key == "" {
			return "", fmt.Errorf("%s is empty", configureKeyFile)
		}
		return key, nil
	}
	if flagAPIKey != "" {
		return strings.TrimSpace(flagAPIKey), nil
	}
	if name := config.EnvAPIKeyName(); name != "" {
		warn("using the key from %s", name)
		return os.Getenv(name), nil
	}
	return "", errors.New("no key given: pass --key-file <path> (preferred), --api-key <KEY>, or set GEMINI_API_KEY")
}

func init() {
	configureCmd.Flags().StringVar(&configureKeyFile, "key-file", "", "file containing the API key; preferred over --api-key")
	configureCmd.Flags().StringVar(&configureModel, "model", "", "default model for this profile: pro, flash, flash-lite, or a concrete id")
	rootCmd.AddCommand(configureCmd)
}
