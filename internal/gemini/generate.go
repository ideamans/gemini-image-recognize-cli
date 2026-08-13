package gemini

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// GenerateRequest is the subset of generateContent this CLI sends. It is built
// here rather than by the caller so that no command ever hand-assembles a
// request body.
type GenerateRequest struct {
	Contents         []Content         `json:"contents"`
	GenerationConfig *GenerationConfig `json:"generationConfig,omitempty"`
}

type Content struct {
	Role  string `json:"role,omitempty"`
	Parts []Part `json:"parts"`
}

type Part struct {
	Text       string      `json:"text,omitempty"`
	InlineData *InlineData `json:"inline_data,omitempty"`
	// Thought marks a reasoning part in responses from thinking models. Those
	// parts must not be concatenated into the answer.
	Thought bool `json:"thought,omitempty"`
}

type InlineData struct {
	MIMEType string `json:"mime_type"`
	Data     string `json:"data"`
}

type GenerationConfig struct {
	Temperature     *float64        `json:"temperature,omitempty"`
	MaxOutputTokens int             `json:"maxOutputTokens,omitempty"`
	ThinkingConfig  *ThinkingConfig `json:"thinkingConfig,omitempty"`
}

// ThinkingConfig is where the two Gemini generations disagree: 2.x takes
// thinkingBudget (a token count, 0 to switch thinking off) and rejects
// thinkingLevel; 3.x takes thinkingLevel ("low" / "high") and rejects
// thinkingBudget. Sending the wrong one is an HTTP 400, so both stay absent
// unless asked for.
type ThinkingConfig struct {
	ThinkingBudget *int   `json:"thinkingBudget,omitempty"`
	ThinkingLevel  string `json:"thinkingLevel,omitempty"`
}

// RecognizeInput is one image plus the prompt that goes with it.
type RecognizeInput struct {
	Model           string
	Prompt          string
	ImageData       []byte
	MIMEType        string
	Temperature     *float64
	MaxOutputTokens int
	// ThinkingBudget is sent only when non-nil (Gemini 2.x).
	ThinkingBudget *int
	// ThinkingLevel is sent only when non-empty (Gemini 3.x).
	ThinkingLevel string
}

// Usage is the token accounting the API reports back.
type Usage struct {
	PromptTokens   int `json:"prompt_tokens"`
	OutputTokens   int `json:"output_tokens"`
	ThoughtsTokens int `json:"thoughts_tokens,omitempty"`
	TotalTokens    int `json:"total_tokens"`
}

// GenerateResult is the useful part of a generateContent response.
type GenerateResult struct {
	Text         string
	FinishReason string
	ModelVersion string
	Usage        Usage
}

// BuildRequest assembles the request body. It is exported so that --dry-run can
// show exactly what would be sent without sending it.
func BuildRequest(in RecognizeInput) GenerateRequest {
	req := GenerateRequest{
		Contents: []Content{{
			Role: "user",
			Parts: []Part{
				{InlineData: &InlineData{
					MIMEType: in.MIMEType,
					Data:     base64.StdEncoding.EncodeToString(in.ImageData),
				}},
				{Text: in.Prompt},
			},
		}},
	}
	if in.Temperature != nil || in.MaxOutputTokens > 0 || in.ThinkingBudget != nil || in.ThinkingLevel != "" {
		req.GenerationConfig = &GenerationConfig{
			Temperature:     in.Temperature,
			MaxOutputTokens: in.MaxOutputTokens,
		}
		if in.ThinkingBudget != nil || in.ThinkingLevel != "" {
			req.GenerationConfig.ThinkingConfig = &ThinkingConfig{
				ThinkingBudget: in.ThinkingBudget,
				ThinkingLevel:  in.ThinkingLevel,
			}
		}
	}
	return req
}

// RedactRequest replaces the base64 image payload with a placeholder, for
// printing a request without dumping megabytes of base64.
func RedactRequest(req GenerateRequest) GenerateRequest {
	out := req
	out.Contents = make([]Content, len(req.Contents))
	for i, content := range req.Contents {
		parts := make([]Part, len(content.Parts))
		copy(parts, content.Parts)
		for j, part := range parts {
			if part.InlineData != nil {
				redacted := *part.InlineData
				redacted.Data = fmt.Sprintf("<%d base64 characters omitted>", len(part.InlineData.Data))
				parts[j].InlineData = &redacted
			}
		}
		out.Contents[i] = Content{Role: content.Role, Parts: parts}
	}
	return out
}

// Recognize sends one image and returns the model's answer.
func (c *Client) Recognize(ctx context.Context, in RecognizeInput) (*GenerateResult, error) {
	body, err := json.Marshal(BuildRequest(in))
	if err != nil {
		return nil, err
	}
	path := "/v1beta/models/" + NormalizeModel(in.Model) + ":generateContent"
	data, err := c.Do(ctx, "POST", path, nil, body)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Candidates []struct {
			Content      Content `json:"content"`
			FinishReason string  `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		ModelVersion  string `json:"modelVersion"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
			TotalTokenCount      int `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	result := &GenerateResult{
		ModelVersion: resp.ModelVersion,
		Usage: Usage{
			PromptTokens:   resp.UsageMetadata.PromptTokenCount,
			OutputTokens:   resp.UsageMetadata.CandidatesTokenCount,
			ThoughtsTokens: resp.UsageMetadata.ThoughtsTokenCount,
			TotalTokens:    resp.UsageMetadata.TotalTokenCount,
		},
	}
	if resp.PromptFeedback.BlockReason != "" {
		return result, fmt.Errorf("the request was blocked by a safety filter (%s)", resp.PromptFeedback.BlockReason)
	}
	if len(resp.Candidates) == 0 {
		return result, errors.New("the model returned no candidates")
	}

	candidate := resp.Candidates[0]
	result.FinishReason = candidate.FinishReason

	var text strings.Builder
	for _, part := range candidate.Content.Parts {
		if part.Thought || part.Text == "" {
			continue
		}
		text.WriteString(part.Text)
	}
	result.Text = strings.TrimSpace(text.String())

	if result.Text == "" {
		switch candidate.FinishReason {
		case "MAX_TOKENS":
			return result, errors.New("the model hit maxOutputTokens before writing any answer; raise --max-output-tokens, or spend fewer tokens on thinking (--thinking-budget on Gemini 2.x, --thinking-level low on Gemini 3.x)")
		case "SAFETY", "PROHIBITED_CONTENT", "IMAGE_SAFETY":
			return result, fmt.Errorf("the model refused to describe this image (%s)", candidate.FinishReason)
		case "":
			return result, errors.New("the model returned an empty answer")
		default:
			return result, fmt.Errorf("the model returned an empty answer (finishReason %s)", candidate.FinishReason)
		}
	}
	return result, nil
}
