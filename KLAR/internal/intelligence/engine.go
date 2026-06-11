package intelligence

import (
	"context"
	"net/http"
)

// FailedRequest carries everything the Engine needs to propose a fix.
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
	Source     string  // "cache" | "rules" | "analyst:<provider>"
	Confidence float32
	CacheKey   string
}

// Engine analyses failed requests and returns a correction suggestion.
type Engine interface {
	Suggest(ctx context.Context, req *FailedRequest) (*Suggestion, error)
}

// cortex is the default Engine implementation: runs rule-based strategies
// first, then falls back to the Analyst when no rule matches.
type cortex struct {
	rules   []RuleFunc
	analyst Analyst
	minConf float32
}

// New creates an Engine with the given rule set and Analyst.
func New(rules []RuleFunc, analyst Analyst, minConfidence float32) Engine {
	return &cortex{rules: rules, analyst: analyst, minConf: minConfidence}
}

// NewNoop returns an Engine that always returns nil — used when
// IntelligenceEnabled is false so the interceptor skips self-healing entirely.
func NewNoop() Engine { return noopEngine{} }

type noopEngine struct{}

func (noopEngine) Suggest(_ context.Context, _ *FailedRequest) (*Suggestion, error) {
	return nil, nil
}

func (c *cortex) Suggest(ctx context.Context, req *FailedRequest) (*Suggestion, error) {
	// Rule-based strategies run first — they are cheap and deterministic.
	for _, rule := range c.rules {
		if s, ok := rule(req); ok && s.Confidence >= c.minConf {
			return s, nil
		}
	}

	// Analyst fallback (LLM-backed agent).
	if c.analyst != nil {
		return c.analyst.SuggestFix(ctx, req)
	}
	return nil, nil
}
