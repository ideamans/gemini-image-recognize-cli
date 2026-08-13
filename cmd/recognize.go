package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/ideamans/gemini-image-recognize-cli/internal/gemini"
	"github.com/ideamans/gemini-image-recognize-cli/internal/imageprep"
	"github.com/ideamans/gemini-image-recognize-cli/internal/modelcache"
)

var (
	recognizeModel        string
	recognizeChars        int
	recognizeLanguage     string
	recognizePrompt       string
	recognizePromptFile   string
	recognizeReplace      bool
	recognizeFormat       string
	recognizeMaxBytes     string
	recognizeMaxDimension int
	recognizeMinDimension int
	recognizeQuality      int
	recognizeForceJPEG    bool
	recognizeConcurrency  int
	recognizeTemperature  float64
	recognizeMaxOutTokens int
	recognizeThinking     int
	recognizeThinkLevel   string
	recognizeFilesFrom    string
	recognizeFailFast     bool
)

// recognizeOutput is the JSON record for one image. The same struct is one line
// of --format jsonl, which is what a batch is meant to be parsed from.
type recognizeOutput struct {
	Path    string                  `json:"path"`
	OK      bool                    `json:"ok"`
	Text    string                  `json:"text,omitempty"`
	Error   string                  `json:"error,omitempty"`
	Model   string                  `json:"model,omitempty"`
	Prompt  string                  `json:"prompt,omitempty"`
	Finish  string                  `json:"finish_reason,omitempty"`
	Usage   *gemini.Usage           `json:"usage,omitempty"`
	Image   *imageprep.Result       `json:"image,omitempty"`
	Request *gemini.GenerateRequest `json:"request,omitempty"`
	Elapsed int64                   `json:"elapsed_ms,omitempty"`
}

var recognizeCmd = &cobra.Command{
	Use:     "recognize <image>...",
	Aliases: []string{"describe"},
	Short:   "Describe images with Gemini and print the text",
	Long: `Send images to Gemini and print what they show.

Each image is shrunk to fit --max-bytes before it is sent: the original is used
untouched when it already fits and is in a format the API takes, and otherwise
it is re-encoded to JPEG and stepped down in resolution until it fits. Use
--dry-run to see exactly what would be sent without spending anything.

The default prompt is written for a text search index: a compact description in
one language, with short visible text transcribed verbatim. --chars sets the
target length (a guideline handed to the model, not a hard limit). --prompt adds
instructions on top; --replace-prompt throws the built-in prompt away entirely.

Reads from stdin when the path is "-". Exits non-zero if any image failed, after
attempting all of them.`,
	Example: `  # one image, text on stdout and nothing else
  gemini-image-recognize recognize photo.jpg

  # a batch into a JSON Lines index, four at a time
  gemini-image-recognize recognize --format jsonl --concurrency 4 shots/*.png > index.jsonl

  # a large batch whose file list does not fit on a command line
  find shots -name '*.jpg' | gemini-image-recognize recognize --files-from - --format jsonl

  # cheapest tier, longer transcription, no API call
  gemini-image-recognize recognize scan.png --model flash-lite --chars 600 --dry-run`,
	Args: cobra.ArbitraryArgs,
	RunE: runRecognize,
}

func runRecognize(cmd *cobra.Command, args []string) error {
	paths, err := recognizePaths(args)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return errors.New("no images given; pass one or more paths, \"-\" for stdin, or --files-from <file>")
	}

	switch recognizeFormat {
	case "text", "json", "jsonl":
	default:
		return fmt.Errorf("unknown --format %q (text, json, jsonl)", recognizeFormat)
	}

	maxBytes, err := parseSize(recognizeMaxBytes)
	if err != nil {
		return fmt.Errorf("--max-bytes: %w", err)
	}

	extra, err := recognizeExtraPrompt(paths)
	if err != nil {
		return err
	}
	prompt := buildPrompt(promptOptions{
		Chars:    recognizeChars,
		Language: recognizeLanguage,
		Extra:    extra,
		Replace:  recognizeReplace,
	})
	if strings.TrimSpace(prompt) == "" {
		return errors.New("--replace-prompt was given but --prompt/--prompt-file is empty")
	}

	creds, err := resolveCredentials()
	if err != nil {
		return err
	}
	client := newClient(creds)

	reference := recognizeModel
	if reference == "" {
		reference = creds.Model
	}
	resolution, err := modelcache.Resolve(cmd.Context(), reference, modelOptions(client, creds.APIBase))
	if err != nil {
		return err
	}
	if resolution.Warning != "" {
		warn("warning: %s", resolution.Warning)
	}

	prepOptions := imageprep.Options{
		MaxBytes:     maxBytes,
		MaxDimension: recognizeMaxDimension,
		Quality:      recognizeQuality,
		MinDimension: recognizeMinDimension,
		ForceJPEG:    recognizeForceJPEG,
	}

	var thinkingBudget *int
	if cmd.Flags().Changed("thinking-budget") {
		if recognizeThinkLevel != "" {
			return errors.New("--thinking-budget and --thinking-level are for different model generations; give only one")
		}
		thinkingBudget = &recognizeThinking
	}
	temperature := recognizeTemperature

	work := func(ctx context.Context, path string) recognizeOutput {
		return recognizeOne(ctx, client, path, recognizeParams{
			Model:           resolution.Model,
			Prompt:          prompt,
			Prep:            prepOptions,
			Temperature:     &temperature,
			MaxOutputTokens: recognizeMaxOutTokens,
			ThinkingBudget:  thinkingBudget,
			ThinkingLevel:   recognizeThinkLevel,
		})
	}

	results := runAll(cmd.Context(), paths, recognizeConcurrency, recognizeFailFast, work)
	return emitResults(results, len(paths) > 1)
}

type recognizeParams struct {
	Model           string
	Prompt          string
	Prep            imageprep.Options
	Temperature     *float64
	MaxOutputTokens int
	ThinkingBudget  *int
	ThinkingLevel   string
}

func recognizeOne(ctx context.Context, client *gemini.Client, path string, params recognizeParams) recognizeOutput {
	out := recognizeOutput{Path: path, Model: params.Model}
	started := time.Now()

	data, err := readImage(path)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	prepared, err := imageprep.Prepare(data, params.Prep)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Image = prepared

	input := gemini.RecognizeInput{
		Model:           params.Model,
		Prompt:          params.Prompt,
		ImageData:       prepared.Data,
		MIMEType:        prepared.MIMEType,
		Temperature:     params.Temperature,
		MaxOutputTokens: params.MaxOutputTokens,
		ThinkingBudget:  params.ThinkingBudget,
		ThinkingLevel:   params.ThinkingLevel,
	}

	if flagDryRun {
		request := gemini.RedactRequest(gemini.BuildRequest(input))
		out.OK = true
		out.Prompt = params.Prompt
		out.Request = &request
		return out
	}

	result, err := client.Recognize(ctx, input)
	out.Elapsed = time.Since(started).Milliseconds()
	if result != nil {
		out.Usage = &result.Usage
		out.Finish = result.FinishReason
		if result.ModelVersion != "" {
			out.Model = result.ModelVersion
		}
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.OK = true
	out.Text = result.Text
	return out
}

// runAll processes the paths with at most concurrency in flight, and returns
// the results in input order regardless of the order they finished in.
func runAll(ctx context.Context, paths []string, concurrency int, failFast bool, work func(context.Context, string) recognizeOutput) []recognizeOutput {
	if concurrency < 1 {
		concurrency = 1
	}
	results := make([]recognizeOutput, len(paths))

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	var once sync.Once
	slots := make(chan struct{}, concurrency)

	for i, path := range paths {
		select {
		case <-ctx.Done():
			results[i] = recognizeOutput{Path: path, Error: "skipped after an earlier failure"}
			continue
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func(i int, path string) {
			defer wg.Done()
			defer func() { <-slots }()
			result := work(ctx, path)
			results[i] = result
			if !result.OK && failFast {
				once.Do(cancel)
			}
		}(i, path)
	}
	wg.Wait()

	for i := range results {
		if results[i].Path == "" {
			results[i] = recognizeOutput{Path: paths[i], Error: "skipped after an earlier failure"}
		}
	}
	return results
}

// emitResults writes stdout in input order and returns a non-nil error when
// anything failed, so that the exit code reflects the batch.
func emitResults(results []recognizeOutput, multiple bool) error {
	failed := 0
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	switch recognizeFormat {
	case "json":
		if err := writeJSON(writer, results); err != nil {
			return err
		}
	case "jsonl":
		encoder := json.NewEncoder(writer)
		encoder.SetEscapeHTML(false)
		for _, result := range results {
			if err := encoder.Encode(result); err != nil {
				return err
			}
		}
	default:
		for _, result := range results {
			if !result.OK {
				continue
			}
			if multiple {
				fmt.Fprintf(writer, "==> %s <==\n", result.Path)
			}
			if flagDryRun {
				writeDryRun(writer, result)
			} else {
				fmt.Fprintln(writer, result.Text)
			}
			if multiple {
				fmt.Fprintln(writer)
			}
		}
	}
	writer.Flush()

	for _, result := range results {
		if !result.OK {
			failed++
			fmt.Fprintf(os.Stderr, "Error: %s: %s\n", result.Path, result.Error)
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d image(s) failed", failed, len(results))
	}
	return nil
}

func writeDryRun(w io.Writer, result recognizeOutput) {
	fmt.Fprintf(w, "model:  %s\n", result.Model)
	if result.Image != nil {
		source := result.Image.Source
		fmt.Fprintf(w, "source: %s %dx%d %s\n", source.Format, source.Width, source.Height, imageprep.HumanBytes(source.Bytes))
		fmt.Fprintf(w, "send:   %s %dx%d %s\n", result.Image.MIMEType, result.Image.Width, result.Image.Height, imageprep.HumanBytes(result.Image.Bytes))
		for _, step := range result.Image.Steps {
			fmt.Fprintf(w, "  step: %s\n", step)
		}
	}
	fmt.Fprintf(w, "prompt:\n%s\n", indent(result.Prompt, "  "))
	fmt.Fprintln(w, "(dry run: nothing was sent)")
}

func indent(text, prefix string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

// recognizePaths merges positional arguments with --files-from.
func recognizePaths(args []string) ([]string, error) {
	paths := append([]string{}, args...)
	if recognizeFilesFrom == "" {
		return paths, nil
	}

	var reader io.Reader
	if recognizeFilesFrom == "-" {
		for _, path := range paths {
			if path == "-" {
				return nil, errors.New(`stdin cannot be both the image and the file list: drop "-" from the arguments or point --files-from at a file`)
			}
		}
		reader = os.Stdin
	} else {
		file, err := os.Open(recognizeFilesFrom)
		if err != nil {
			return nil, fmt.Errorf("--files-from: %w", err)
		}
		defer file.Close()
		reader = file
	}

	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			paths = append(paths, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("--files-from: %w", err)
	}
	return paths, nil
}

func recognizeExtraPrompt(paths []string) (string, error) {
	parts := make([]string, 0, 2)
	if recognizePrompt != "" {
		parts = append(parts, recognizePrompt)
	}
	if recognizePromptFile != "" {
		if recognizePromptFile == "-" {
			for _, path := range paths {
				if path == "-" {
					return "", errors.New(`stdin cannot be both the image and the prompt file`)
				}
			}
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return "", fmt.Errorf("--prompt-file: %w", err)
			}
			parts = append(parts, string(data))
		} else {
			data, err := os.ReadFile(recognizePromptFile)
			if err != nil {
				return "", fmt.Errorf("--prompt-file: %w", err)
			}
			parts = append(parts, string(data))
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n")), nil
}

func readImage(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// parseSize accepts plain byte counts and the usual suffixes, so that
// --max-bytes 4MB and --max-bytes 4194304 both work.
func parseSize(value string) (int64, error) {
	text := strings.TrimSpace(strings.ToUpper(value))
	if text == "" {
		return 0, errors.New("empty size")
	}
	multiplier := int64(1)
	switch {
	case strings.HasSuffix(text, "KIB"), strings.HasSuffix(text, "KB"), strings.HasSuffix(text, "K"):
		multiplier = 1 << 10
	case strings.HasSuffix(text, "MIB"), strings.HasSuffix(text, "MB"), strings.HasSuffix(text, "M"):
		multiplier = 1 << 20
	case strings.HasSuffix(text, "GIB"), strings.HasSuffix(text, "GB"), strings.HasSuffix(text, "G"):
		multiplier = 1 << 30
	}
	digits := strings.TrimRight(text, "KMGIB")
	number, err := strconv.ParseFloat(strings.TrimSpace(digits), 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a size (try 4MiB, 800KB or 4194304)", value)
	}
	size := int64(number * float64(multiplier))
	if size <= 0 {
		return 0, fmt.Errorf("%q is not a positive size", value)
	}
	return size, nil
}

func init() {
	f := recognizeCmd.Flags()
	f.StringVar(&recognizeModel, "model", "", "model: the alias pro, flash or flash-lite, or a concrete id such as gemini-3.1-flash-lite (default: flash)")
	f.IntVar(&recognizeChars, "chars", 200, "target description length in characters; a guideline handed to the model, not a hard limit")
	f.StringVar(&recognizeLanguage, "language", "ja", "language to describe the image in (ja, en, ... or a language name)")
	f.StringVar(&recognizePrompt, "prompt", "", "extra instructions appended to the built-in prompt")
	f.StringVar(&recognizePromptFile, "prompt-file", "", "read the extra instructions from a file (\"-\" for stdin)")
	f.BoolVar(&recognizeReplace, "replace-prompt", false, "use --prompt/--prompt-file as the whole prompt instead of adding to the built-in one")
	f.StringVar(&recognizeFormat, "format", "text", "output format: text (the description only), json, jsonl (one record per image)")
	f.StringVar(&recognizeMaxBytes, "max-bytes", "4MiB", "ceiling for the image actually sent; base64 adds about a third on top of this")
	f.IntVar(&recognizeMaxDimension, "max-dimension", imageprep.DefaultMaxDimension, "cap on the longest side in pixels; 0 leaves the resolution alone")
	f.IntVar(&recognizeMinDimension, "min-dimension", imageprep.DefaultMinDimension, "the ladder fails rather than shrinking below this")
	f.IntVar(&recognizeQuality, "quality", imageprep.DefaultQuality, "JPEG quality of the first re-encode attempt")
	f.BoolVar(&recognizeForceJPEG, "force-jpeg", false, "re-encode to JPEG even when the original would have been accepted as is")
	f.IntVar(&recognizeConcurrency, "concurrency", 1, "images in flight at once; raise it for batches, but expect HTTP 429 on a free-tier key")
	f.Float64Var(&recognizeTemperature, "temperature", 0.2, "sampling temperature; low keeps index entries repeatable")
	f.IntVar(&recognizeMaxOutTokens, "max-output-tokens", 0, "cap the answer length in tokens; 0 leaves it to the model")
	f.IntVar(&recognizeThinking, "thinking-budget", 0, "Gemini 2.x only: thinking token budget, sent only when the flag is given; 0 switches thinking off and cuts the bill")
	f.StringVar(&recognizeThinkLevel, "thinking-level", "", "Gemini 3.x only: thinking level, low or high; low cuts the bill on a batch")
	f.StringVar(&recognizeFilesFrom, "files-from", "", "read image paths from a file, one per line (\"-\" for stdin)")
	f.BoolVar(&recognizeFailFast, "fail-fast", false, "stop the batch at the first failure instead of attempting every image")
	rootCmd.AddCommand(recognizeCmd)
}
