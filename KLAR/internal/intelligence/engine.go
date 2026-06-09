package intelligence

import (
	"context"
	"net/http"
)

// FailedRequest carries everything the engine needs to propose a fix.
type FailedRequest struct {
	TargetURL      string
	Method         string
	RequestHeaders http.Header
	RequestBody    []byte
	StatusCode     int
	ErrorBody      []byte
}

// Suggestion is a proposed corrected request.
type Suggestion struct {
	NewBody    []byte
	NewHeaders http.Header
	Source     string  // "cache" | "rules" | "llm"
	Confidence float32
	CacheKey   string
}

// Engine analyses failed requests and returns a correction suggestion.
type Engine interface {
	Suggest(ctx context.Context, req *FailedRequest) (*Suggestion, error)
}

type engine struct {
	rules  []RuleFunc
	llm    LLMClient
	minConf float32
}

// New creates an Engine with the given rule set and LLM client.
func New(rules []RuleFunc, llm LLMClient, minConfidence float32) Engine {
	return &engine{rules: rules, llm: llm, minConf: minConfidence}
}

func (e *engine) Suggest(ctx context.Context, req *FailedRequest) (*Suggestion, error) {
	// Try each rule in order; first match wins.
	for _, rule := range e.rules {
		if s, ok := rule(req); ok {
			if s.Confidence >= e.minConf {
				return s, nil
			}
		}
	}

	// Fall back to LLM.
	if e.llm != nil {
		return e.llmSuggest(ctx, req)
	}

	return nil, nil
}

func (e *engine) llmSuggest(ctx context.Context, req *FailedRequest) (*Suggestion, error) {
	prompt := buildPrompt(req)
	raw, err := e.llm.Complete(ctx, prompt)
	if err != nil || raw == "" {
		return nil, err
	}
	body := parseJSONBody(raw)
	if body == nil || jsonEqual(body, req.RequestBody) {
		return nil, nil
	}
	return &Suggestion{
		NewBody:    body,
		Source:     "llm",
		Confidence: 0.65,
	}, nil
}
