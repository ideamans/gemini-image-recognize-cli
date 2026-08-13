package cmd

import (
	"fmt"
	"strings"
)

// languageNames turns the codes people actually pass into something the model
// reads unambiguously. Anything not listed is interpolated as given, so
// `--language "Brazilian Portuguese"` works too.
var languageNames = map[string]string{
	"ja":    "Japanese",
	"en":    "English",
	"zh":    "Chinese",
	"zh-tw": "Traditional Chinese",
	"ko":    "Korean",
	"fr":    "French",
	"de":    "German",
	"es":    "Spanish",
	"pt":    "Portuguese",
	"it":    "Italian",
	"th":    "Thai",
	"vi":    "Vietnamese",
	"id":    "Indonesian",
}

func languageName(code string) string {
	if name, ok := languageNames[strings.ToLower(strings.TrimSpace(code))]; ok {
		return name
	}
	return code
}

type promptOptions struct {
	Chars    int
	Language string
	Extra    string
	Replace  bool
}

// buildPrompt writes the instruction sent with every image.
//
// It is built here rather than left to the caller for the reason the house
// standard gives: an agent that has to hand-assemble a prompt produces a
// different index entry every run, and an index is only searchable if its
// entries are written the same way.
func buildPrompt(o promptOptions) string {
	extra := strings.TrimSpace(o.Extra)
	if o.Replace {
		return extra
	}

	language := languageName(o.Language)
	var b strings.Builder
	fmt.Fprintf(&b, `You are writing an entry for a text-based image search index.

Describe this image so that someone searching the index in %s can find it again.

Rules:
1. Write in %s.
2. Aim for roughly %d characters. This is a guideline, not a limit: go longer when the image genuinely holds more, and stop early when it does not.
3. Open with what the image is (photograph, screenshot, diagram, slide, product shot, scanned document, illustration, chart) and its main subject. Then cover the setting, notable objects, colours, layout and mood.
4. Transcribe visible text verbatim when there is little of it — signs, captions, UI labels, slide titles, chart axes. When the image is dense with text, transcribe the most prominent lines and summarise the rest.
5. Describe people only by what is visible: how many, clothing, posture, what they are doing. Do not guess at names, identity, ethnicity, age or feelings.
6. State only what is actually visible. Do not invent context.
7. Reply with plain running text: no Markdown, no headings, no bullet lists, and no opening phrase such as "This image shows".`,
		language, language, o.Chars)

	if extra != "" {
		fmt.Fprintf(&b, "\n\nAdditional instructions from the operator, which take precedence over the rules above:\n%s", extra)
	}
	return b.String()
}
