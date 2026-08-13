package gemini

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client := New("test-key", server.URL, 5*time.Second, 3)
	client.Sleep = func(time.Duration) {} // no real backoff in tests
	return client
}

func TestDoSendsTheKeyInAHeaderNotTheQueryString(t *testing.T) {
	var gotKey, gotQuery string
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		gotQuery = r.URL.RawQuery
		w.Write([]byte(`{}`))
	})

	if _, err := client.Do(context.Background(), "GET", "/v1beta/models", nil, nil); err != nil {
		t.Fatal(err)
	}
	if gotKey != "test-key" {
		t.Errorf("x-goog-api-key = %q, want test-key", gotKey)
	}
	if strings.Contains(gotQuery, "test-key") {
		t.Errorf("the key leaked into the query string: %q", gotQuery)
	}
}

func TestDoRetriesRateLimitsAndServerErrors(t *testing.T) {
	attempts := 0
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		switch attempts {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Write([]byte(`{"ok":true}`))
		}
	})

	data, err := client.Do(context.Background(), "GET", "/v1beta/models", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 3 {
		t.Errorf("made %d attempts, want 3", attempts)
	}
	if string(data) != `{"ok":true}` {
		t.Errorf("body = %s", data)
	}
}

func TestDoDoesNotRetryAClientError(t *testing.T) {
	attempts := 0
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"API key not valid","status":"INVALID_ARGUMENT"}}`))
	})

	_, err := client.Do(context.Background(), "GET", "/v1beta/models", nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if attempts != 1 {
		t.Errorf("made %d attempts; a 400 is not retryable", attempts)
	}
	if !strings.Contains(err.Error(), "API key not valid") {
		t.Errorf("the API's own message must survive into the error, got: %v", err)
	}
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.StatusCode != 400 {
		t.Errorf("error = %#v, want an *APIError carrying 400", err)
	}
}

func TestListModelsFollowsPagination(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("pageToken") == "" {
			w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash"}],"nextPageToken":"next"}`))
			return
		}
		w.Write([]byte(`{"models":[{"name":"models/gemini-3.6-flash"}]}`))
	})

	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("got %d models, want both pages", len(models))
	}
}

func TestRecognizeSkipsThoughtParts(t *testing.T) {
	client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var request GenerateRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if request.Contents[0].Parts[0].InlineData == nil {
			t.Error("the image part is missing")
		}
		w.Write([]byte(`{
			"candidates":[{"content":{"parts":[
				{"text":"reasoning that must not be indexed","thought":true},
				{"text":"  A red bicycle.  "}
			]},"finishReason":"STOP"}],
			"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"totalTokenCount":15},
			"modelVersion":"gemini-3.6-flash"}`))
	})

	result, err := client.Recognize(context.Background(), RecognizeInput{
		Model:     "flash",
		Prompt:    "describe",
		ImageData: []byte("fake"),
		MIMEType:  "image/jpeg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "A red bicycle." {
		t.Errorf("text = %q; thought parts must be dropped and whitespace trimmed", result.Text)
	}
	if result.Usage.TotalTokens != 15 || result.ModelVersion != "gemini-3.6-flash" {
		t.Errorf("usage/model not carried through: %+v", result)
	}
}

func TestRecognizeExplainsAnEmptyAnswer(t *testing.T) {
	cases := map[string]string{
		`{"candidates":[{"content":{"parts":[]},"finishReason":"MAX_TOKENS"}]}`: "max-output-tokens",
		`{"candidates":[{"content":{"parts":[]},"finishReason":"SAFETY"}]}`:     "refused",
		`{"promptFeedback":{"blockReason":"SAFETY"}}`:                           "safety filter",
	}
	for body, want := range cases {
		client := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(body))
		})
		_, err := client.Recognize(context.Background(), RecognizeInput{Model: "flash", ImageData: []byte("x"), MIMEType: "image/jpeg"})
		if err == nil {
			t.Fatalf("expected an error for %s", body)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error for %s = %v, want it to mention %q", body, err, want)
		}
	}
}

func TestBuildRequestOmitsThinkingConfigUnlessAsked(t *testing.T) {
	plain := BuildRequest(RecognizeInput{Model: "flash", ImageData: []byte("x"), MIMEType: "image/jpeg"})
	if plain.GenerationConfig != nil {
		t.Errorf("generationConfig = %+v, want it absent when nothing was configured", plain.GenerationConfig)
	}

	budget := 0
	withBudget := BuildRequest(RecognizeInput{ThinkingBudget: &budget})
	if withBudget.GenerationConfig.ThinkingConfig.ThinkingBudget == nil {
		t.Error("a zero thinking budget must still be sent — that is how thinking is switched off")
	}
	if withBudget.GenerationConfig.ThinkingConfig.ThinkingLevel != "" {
		t.Error("thinkingLevel must not appear alongside thinkingBudget; the API rejects the pair")
	}
}

func TestRedactRequestKeepsTheBase64OutOfOutput(t *testing.T) {
	request := BuildRequest(RecognizeInput{ImageData: []byte("some image bytes"), MIMEType: "image/jpeg", Prompt: "describe"})
	redacted := RedactRequest(request)

	if strings.Contains(redacted.Contents[0].Parts[0].InlineData.Data, "c29tZSB") {
		t.Error("the base64 payload survived redaction")
	}
	if request.Contents[0].Parts[0].InlineData.Data == redacted.Contents[0].Parts[0].InlineData.Data {
		t.Error("redaction must not mutate the original request")
	}
	if redacted.Contents[0].Parts[1].Text != "describe" {
		t.Error("the prompt must survive redaction")
	}
}
