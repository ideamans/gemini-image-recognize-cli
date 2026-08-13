package cmd

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"4194304": 4194304,
		"4MiB":    4 << 20,
		"4MB":     4 << 20,
		"4m":      4 << 20,
		"800KB":   800 << 10,
		"1.5MB":   1536 << 10,
		"2G":      2 << 30,
		" 512k ":  512 << 10,
	}
	for in, want := range cases {
		got, err := parseSize(in)
		if err != nil {
			t.Errorf("parseSize(%q): %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("parseSize(%q) = %d, want %d", in, got, want)
		}
	}

	for _, in := range []string{"", "big", "-1", "0", "MB"} {
		if _, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) should have failed", in)
		}
	}
}

func TestBuildPromptCarriesTheTargetLengthAndLanguage(t *testing.T) {
	prompt := buildPrompt(promptOptions{Chars: 350, Language: "ja"})

	if !strings.Contains(prompt, "350") {
		t.Error("the target length must reach the model")
	}
	if !strings.Contains(prompt, "Japanese") {
		t.Errorf("the language code should be expanded to a name the model reads unambiguously:\n%s", prompt)
	}
	if strings.Contains(prompt, "Additional instructions") {
		t.Error("there were no additional instructions to add")
	}
}

func TestBuildPromptAppendsAndReplaces(t *testing.T) {
	appended := buildPrompt(promptOptions{Chars: 200, Language: "en", Extra: "Name the product SKU if visible."})
	if !strings.Contains(appended, "Name the product SKU") {
		t.Error("--prompt must be appended")
	}
	if !strings.Contains(appended, "search index") {
		t.Error("--prompt must add to the built-in prompt, not replace it")
	}

	replaced := buildPrompt(promptOptions{Chars: 200, Language: "en", Extra: "Only the SKU.", Replace: true})
	if replaced != "Only the SKU." {
		t.Errorf("--replace-prompt must discard the built-in prompt, got: %q", replaced)
	}
}

func TestLanguageNameFallsBackToWhatWasGiven(t *testing.T) {
	if got := languageName("ja"); got != "Japanese" {
		t.Errorf("languageName(ja) = %q", got)
	}
	if got := languageName("Brazilian Portuguese"); got != "Brazilian Portuguese" {
		t.Errorf("an unlisted language must pass through unchanged, got %q", got)
	}
}

func TestRunAllKeepsInputOrder(t *testing.T) {
	paths := []string{"a", "b", "c", "d"}
	work := func(ctx context.Context, path string) recognizeOutput {
		return recognizeOutput{Path: path, OK: true, Text: strings.ToUpper(path)}
	}

	results := runAll(context.Background(), paths, 4, false, work)
	if len(results) != len(paths) {
		t.Fatalf("got %d results, want %d", len(results), len(paths))
	}
	for i, path := range paths {
		if results[i].Path != path {
			t.Errorf("result %d is %q, want %q — concurrent work must still report in input order", i, results[i].Path, path)
		}
	}
}

func TestRunAllAttemptsEveryImageByDefault(t *testing.T) {
	work := func(ctx context.Context, path string) recognizeOutput {
		if path == "bad" {
			return recognizeOutput{Path: path, Error: "boom"}
		}
		return recognizeOutput{Path: path, OK: true}
	}

	results := runAll(context.Background(), []string{"bad", "good"}, 1, false, work)
	if results[1].OK != true {
		t.Error("a failure must not stop the rest of the batch unless --fail-fast was given")
	}
}

func TestRunAllFailFastStopsTheBatch(t *testing.T) {
	attempted := 0
	work := func(ctx context.Context, path string) recognizeOutput {
		attempted++
		if path == "bad" {
			return recognizeOutput{Path: path, Error: "boom"}
		}
		return recognizeOutput{Path: path, OK: true}
	}

	paths := []string{"bad", "1", "2", "3", "4", "5", "6", "7"}
	results := runAll(context.Background(), paths, 1, true, work)
	if attempted == len(paths) {
		t.Error("--fail-fast should have stopped the batch early")
	}
	if results[len(results)-1].OK {
		t.Error("skipped images must not be reported as successful")
	}
	if !strings.Contains(results[len(results)-1].Error, "skipped") {
		t.Errorf("a skipped image should say so, got %q", results[len(results)-1].Error)
	}
}

func TestRecognizePathsRejectsStdinForBothImageAndList(t *testing.T) {
	t.Cleanup(func() { recognizeFilesFrom = "" })
	recognizeFilesFrom = "-"

	_, err := recognizePaths([]string{"-"})
	if err == nil {
		t.Fatal("expected an error when stdin is asked to be two things at once")
	}
	if !strings.Contains(err.Error(), "stdin") {
		t.Errorf("the error should explain the conflict, got: %v", err)
	}
}

func TestRecognizePathsReadsAFileList(t *testing.T) {
	dir := t.TempDir()
	list := dir + "/list.txt"
	if err := os.WriteFile(list, []byte("one.jpg\n\n  two.png  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { recognizeFilesFrom = "" })
	recognizeFilesFrom = list

	paths, err := recognizePaths([]string{"zero.gif"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"zero.gif", "one.jpg", "two.png"}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("paths[%d] = %q, want %q", i, paths[i], want[i])
		}
	}
}
