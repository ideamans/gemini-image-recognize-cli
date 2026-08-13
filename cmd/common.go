package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/ideamans/gemini-image-recognize-cli/internal/config"
	"github.com/ideamans/gemini-image-recognize-cli/internal/gemini"
	"github.com/ideamans/gemini-image-recognize-cli/internal/modelcache"
)

// resolveCredentials applies flag > environment > profile.
func resolveCredentials() (*config.Credentials, error) {
	return config.Resolve(config.Options{
		APIKey:  flagAPIKey,
		Profile: flagProfile,
		APIBase: flagAPIBase,
	})
}

func newClient(creds *config.Credentials) *gemini.Client {
	return gemini.New(creds.APIKey, creds.APIBase, flagTimeout, flagRetries)
}

// modelOptions wires the model resolver to a client built from these
// credentials.
func modelOptions(client *gemini.Client, apiBase string) modelcache.Options {
	return modelcache.Options{
		APIBase: apiBase,
		TTL:     flagModelCacheTTL,
		Refresh: flagRefreshModels,
		List: func(ctx context.Context) ([]gemini.Model, error) {
			return client.ListModels(ctx)
		},
	}
}

// warn writes an advisory to stderr. stdout carries the result and nothing
// else, so anything the caller is not parsing goes here.
func warn(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// writeJSON prints a value as indented JSON on stdout.
func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}
