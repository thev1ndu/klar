package intelligence

import (
	"context"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// anthropicAnalyst implements Analyst using the Anthropic Messages API (Claude).
type anthropicAnalyst struct {
	client *anthropic.Client
	model  anthropic.Model
}

// NewAnthropicAnalyst creates an Analyst backed by Claude.
// model defaults to claude-haiku-4-5 when empty.
func NewAnthropicAnalyst(apiKey, model string) (Analyst, error) {
	if apiKey == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is required for the anthropic provider")
	}
	m := anthropic.Model(model)
	if m == "" {
		m = anthropic.ModelClaudeHaiku4_5_20251001
	}
	c := anthropic.NewClient(option.WithAPIKey(apiKey))
	return &anthropicAnalyst{client: &c, model: m}, nil
}

func (a *anthropicAnalyst) SuggestFix(ctx context.Context, req *FailedRequest) (*Suggestion, error) {
	raw, err := a.complete(ctx, buildFixPrompt(req))
	if err != nil || raw == "" {
		return nil, err
	}
	body := parseJSONBody(raw)
	if body == nil || jsonEqual(body, req.RequestBody) {
		return nil, nil
	}
	return &Suggestion{NewBody: body, NewHeaders: req.RequestHeaders, Source: "analyst:anthropic", Confidence: 0.70}, nil
}

func (a *anthropicAnalyst) ResolveParams(ctx context.Context, intent, targetURL string) (map[string]any, error) {
	raw, err := a.complete(ctx, buildResolvePrompt(intent, targetURL))
	if err != nil || raw == "" {
		return nil, err
	}
	return parseParamMap(raw)
}

func (a *anthropicAnalyst) complete(ctx context.Context, prompt string) (string, error) {
	msg, err := a.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     a.model,
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)),
		},
	})
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, block := range msg.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}
	return sb.String(), nil
}
