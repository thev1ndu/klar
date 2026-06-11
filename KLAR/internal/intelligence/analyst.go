package intelligence

import "context"

// Analyst is the AI reasoning agent at the core of KLAR's intelligence layer.
// Unlike a plain text completer, an Analyst understands API failures and
// natural-language intents, producing structured, actionable outputs.
//
// KLAR ships three concrete Analysts (Anthropic, OpenAI, Gemini) plus a
// no-op fallback. Select one via the LLM_PROVIDER config key.
type Analyst interface {
	// SuggestFix proposes a corrected request for a failed API call.
	SuggestFix(ctx context.Context, req *FailedRequest) (*Suggestion, error)

	// ResolveParams converts a natural-language intent into structured
	// API parameters for the given endpoint URL.
	ResolveParams(ctx context.Context, intent, targetURL string) (map[string]any, error)
}

// noopAnalyst satisfies Analyst without contacting any external service.
type noopAnalyst struct{}

func (noopAnalyst) SuggestFix(_ context.Context, _ *FailedRequest) (*Suggestion, error) {
	return nil, nil
}

func (noopAnalyst) ResolveParams(_ context.Context, _, _ string) (map[string]any, error) {
	return nil, nil
}

// NewNoopAnalyst returns an Analyst that always declines to act.
// Used when no AI provider is configured or when intelligence is disabled.
func NewNoopAnalyst() Analyst { return noopAnalyst{} }
