package cmd

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var (
	apiMethod string
	apiData   string
	apiQuery  []string
)

var apiCmd = &cobra.Command{
	Use:   "api <path>",
	Short: "Call any Gemini API endpoint with the resolved credentials",
	Long: `Send a raw request to the Gemini API.

The escape hatch for everything this CLI does not wrap: it reuses the resolved
API key and base URL, applies the same retry policy, and writes the response
body to stdout untouched. A non-2xx response goes to stderr and exits 1.

The API is documented at https://ai.google.dev/api`,
	Example: `  gemini-image-recognize api /v1beta/models
  gemini-image-recognize api /v1beta/models/gemini-2.5-flash
  gemini-image-recognize api -X POST /v1beta/models/gemini-2.5-flash:countTokens --data @body.json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		creds, err := resolveCredentials()
		if err != nil {
			return err
		}

		query := url.Values{}
		for _, pair := range apiQuery {
			key, value, found := strings.Cut(pair, "=")
			if !found {
				return fmt.Errorf("--query %q is not key=value", pair)
			}
			query.Add(key, value)
		}

		var body []byte
		if apiData != "" {
			body, err = readData(apiData)
			if err != nil {
				return err
			}
		}

		method := strings.ToUpper(apiMethod)
		if flagDryRun {
			fmt.Printf("would send %s %s%s\n", method, creds.APIBase, args[0])
			if len(query) > 0 {
				fmt.Printf("query: %s\n", query.Encode())
			}
			if len(body) > 0 {
				fmt.Printf("body:\n%s\n", body)
			}
			return nil
		}

		response, err := newClient(creds).Do(cmd.Context(), method, args[0], query, body)
		if err != nil {
			return err
		}
		os.Stdout.Write(response)
		if len(response) > 0 && response[len(response)-1] != '\n' {
			fmt.Println()
		}
		return nil
	},
}

// readData accepts a literal body, @file, or "-" for stdin. Long or
// symbol-heavy JSON goes through a file because shell quoting is where callers
// break.
func readData(value string) ([]byte, error) {
	switch {
	case value == "-":
		return io.ReadAll(os.Stdin)
	case strings.HasPrefix(value, "@"):
		return os.ReadFile(strings.TrimPrefix(value, "@"))
	default:
		return []byte(value), nil
	}
}

func init() {
	apiCmd.Flags().StringVarP(&apiMethod, "method", "X", "GET", "HTTP method")
	apiCmd.Flags().StringVarP(&apiData, "data", "d", "", "request body: a literal string, @file, or \"-\" for stdin")
	apiCmd.Flags().StringArrayVar(&apiQuery, "query", nil, "query parameter as key=value; repeatable")
	rootCmd.AddCommand(apiCmd)
}
