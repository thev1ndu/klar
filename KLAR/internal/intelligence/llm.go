package intelligence

import (
	"context"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// LLMClient sends a prompt and returns the model's text response.
type LLMClient interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// noopClient returns empty string — used when no API key is configured.
type noopClient struct{}

func (noopClient) Complete(_ context.Context, _ string) (string, error) { return "", nil }

// NewNoopClient returns an LLM client that always declines to suggest.
func NewNoopClient() LLMClient { return noopClient{} }

// anthropicClient calls the Anthropic Messages API.
type anthropicClient struct {
	client *anthropic.Client
	model  anthropic.Model
}

// NewAnthropicClient creates an Anthropic LLM client.
func NewAnthropicClient(apiKey, model string) (LLMClient, error) {
	if apiKey == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is required for the anthropic provider")
	}
	m := anthropic.Model(model)
	if m == "" {
		m = anthropic.ModelClaudeHaiku4_5_20251001
	}
	c := anthropic.NewClient(option.WithAPIKey(apiKey))
	return &anthropicClient{client: &c, model: m}, nil
}

func (a *anthropicClient) Complete(ctx context.Context, prompt string) (string, error) {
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
