package intelligence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

const geminiBaseURL = "https://generativelanguage.googleapis.com/v1beta/models"

// geminiAnalyst implements Analyst using the Google Gemini generateContent API.
type geminiAnalyst struct {
	apiKey string
	model  string
	http   *http.Client
}

// NewGeminiAnalyst creates an Analyst backed by Google Gemini.
// model defaults to gemini-2.0-flash when empty.
func NewGeminiAnalyst(apiKey, model string) (Analyst, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY is required for the gemini provider")
	}
	if model == "" {
		model = "gemini-2.0-flash"
	}
	return &geminiAnalyst{apiKey: apiKey, model: model, http: &http.Client{}}, nil
}

func (g *geminiAnalyst) SuggestFix(ctx context.Context, req *FailedRequest) (*Suggestion, error) {
	raw, err := g.complete(ctx, buildFixPrompt(req))
	if err != nil || raw == "" {
		return nil, err
	}
	body := parseJSONBody(raw)
	if body == nil || jsonEqual(body, req.RequestBody) {
		return nil, nil
	}
	return &Suggestion{NewBody: body, NewHeaders: req.RequestHeaders, Source: "analyst:gemini", Confidence: 0.70}, nil
}

func (g *geminiAnalyst) ResolveParams(ctx context.Context, intent, targetURL string) (map[string]any, error) {
	raw, err := g.complete(ctx, buildResolvePrompt(intent, targetURL))
	if err != nil || raw == "" {
		return nil, err
	}
	return parseParamMap(raw)
}

// Gemini wire types — kept local to avoid SDK dependency.
type geminiRequest struct {
	Contents []geminiContent `json:"contents"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
}

func (g *geminiAnalyst) complete(ctx context.Context, prompt string) (string, error) {
	endpoint := fmt.Sprintf("%s/%s:generateContent?key=%s",
		geminiBaseURL, g.model, url.QueryEscape(g.apiKey))

	payload := geminiRequest{
		Contents: []geminiContent{{Parts: []geminiPart{{Text: prompt}}}},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("gemini API error %d: %s", resp.StatusCode, string(errBody))
	}

	var out geminiResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return "", nil
	}
	return out.Candidates[0].Content.Parts[0].Text, nil
}
