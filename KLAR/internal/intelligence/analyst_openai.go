package intelligence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

const openaiEndpoint = "https://api.openai.com/v1/chat/completions"

// openaiAnalyst implements Analyst using the OpenAI Chat Completions API.
type openaiAnalyst struct {
	apiKey string
	model  string
	http   *http.Client
}

// NewOpenAIAnalyst creates an Analyst backed by OpenAI.
// model defaults to gpt-4o-mini when empty.
func NewOpenAIAnalyst(apiKey, model string) (Analyst, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is required for the openai provider")
	}
	if model == "" {
		model = "gpt-4o-mini"
	}
	return &openaiAnalyst{apiKey: apiKey, model: model, http: &http.Client{}}, nil
}

func (o *openaiAnalyst) SuggestFix(ctx context.Context, req *FailedRequest) (*Suggestion, error) {
	raw, err := o.complete(ctx, buildFixPrompt(req))
	if err != nil || raw == "" {
		return nil, err
	}
	body := parseJSONBody(raw)
	if body == nil || jsonEqual(body, req.RequestBody) {
		return nil, nil
	}
	return &Suggestion{NewBody: body, NewHeaders: req.RequestHeaders, Source: "analyst:openai", Confidence: 0.70}, nil
}

func (o *openaiAnalyst) ResolveParams(ctx context.Context, intent, targetURL string) (map[string]any, error) {
	raw, err := o.complete(ctx, buildResolvePrompt(intent, targetURL))
	if err != nil || raw == "" {
		return nil, err
	}
	return parseParamMap(raw)
}

// openAI wire types — kept local to avoid SDK dependency.
type openaiChatRequest struct {
	Model     string          `json:"model"`
	Messages  []openaiMessage `json:"messages"`
	MaxTokens int             `json:"max_tokens"`
}

type openaiMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openaiChatResponse struct {
	Choices []struct {
		Message openaiMessage `json:"message"`
	} `json:"choices"`
}

func (o *openaiAnalyst) complete(ctx context.Context, prompt string) (string, error) {
	payload := openaiChatRequest{
		Model:     o.model,
		Messages:  []openaiMessage{{Role: "user", Content: prompt}},
		MaxTokens: 1024,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openaiEndpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.apiKey)

	resp, err := o.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("openai API error %d: %s", resp.StatusCode, string(errBody))
	}

	var out openaiChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", nil
	}
	return out.Choices[0].Message.Content, nil
}
