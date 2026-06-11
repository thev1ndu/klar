package intelligence

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Probe discovers and models the parameter schema of external API endpoints.
//
// It has two complementary roles:
//  1. Schema learning — observes error responses from live APIs and extracts
//     parameter hints (field names, types, required/optional status).
//  2. Intent resolution — accepts natural-language descriptions such as
//     "get the weather of colombo" and, with help from the Analyst, converts
//     them into the structured parameters the target API expects.
//
// Probe is safe for concurrent use.
type Probe struct {
	analyst Analyst
	mu      sync.RWMutex
	schemas map[string]*EndpointSchema
}

// EndpointSchema is a live model of one API endpoint's parameter requirements,
// built incrementally from observed traffic.
type EndpointSchema struct {
	URL       string
	Params    []ParamSpec
	UpdatedAt time.Time
	HitCount  int
}

// ParamSpec describes a single discovered API parameter.
type ParamSpec struct {
	Name     string // parameter name
	In       string // "query" | "body" | "header" | "path"
	Type     string // "string" | "number" | "boolean" | "object" | "array"
	Required bool
	Example  any
}

// NewProbe creates a Probe backed by the given Analyst.
func NewProbe(analyst Analyst) *Probe {
	return &Probe{
		analyst: analyst,
		schemas: make(map[string]*EndpointSchema),
	}
}

// Learn updates the endpoint schema from an observed error response.
// Called automatically by the Interceptor after every correctable failure.
func (p *Probe) Learn(targetURL string, errorBody []byte) {
	params := extractParamsFromError(errorBody)
	if len(params) == 0 {
		return
	}
	key := endpointKey(targetURL)
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.schemas[key]
	if s == nil {
		s = &EndpointSchema{URL: targetURL}
		p.schemas[key] = s
	}
	s.UpdatedAt = time.Now()
	s.HitCount++
	mergeParams(&s.Params, params)
}

// ResolveIntent converts a natural-language request description into structured
// API parameters suitable for the given endpoint.
//
// Example:
//
//	params, _ := probe.ResolveIntent(ctx, "get the weather of colombo", "https://api.openweathermap.org/data/2.5/weather")
//	// → map[string]any{"q": "Colombo", "units": "metric"}
func (p *Probe) ResolveIntent(ctx context.Context, intent, targetURL string) (map[string]any, error) {
	// Pass any learned schema context to help the Analyst.
	schemaHint := p.schemaHint(targetURL)
	fullIntent := intent
	if schemaHint != "" {
		fullIntent = intent + "\n\nKnown parameters for this endpoint: " + schemaHint
	}
	return p.analyst.ResolveParams(ctx, fullIntent, targetURL)
}

// Schema returns the learned schema for the given URL, or nil.
func (p *Probe) Schema(targetURL string) *EndpointSchema {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.schemas[endpointKey(targetURL)]
}

// AllSchemas returns a snapshot of every learned endpoint schema.
func (p *Probe) AllSchemas() map[string]*EndpointSchema {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make(map[string]*EndpointSchema, len(p.schemas))
	for k, v := range p.schemas {
		out[k] = v
	}
	return out
}

// ── internal helpers ─────────────────────────────────────────────────────────

var (
	missingFieldRE = regexp.MustCompile(
		`(?i)(?:missing|required)\s+(?:field\s+|param(?:eter)?\s+)?['"` + "`" + `]?(\w+)['"` + "`" + `]?`,
	)
)

// extractParamsFromError parses common API validation error formats.
func extractParamsFromError(errBody []byte) []ParamSpec {
	// Try structured JSON first (e.g. {errors: {field: "message"}}).
	var m map[string]any
	if json.Unmarshal(errBody, &m) == nil {
		if specs, ok := extractJSONErrorFields(m); ok {
			return specs
		}
	}

	// Fall back to regex over the raw text.
	var specs []ParamSpec
	for _, match := range missingFieldRE.FindAllStringSubmatch(string(errBody), -1) {
		if len(match) >= 2 {
			specs = append(specs, ParamSpec{
				Name:     match[1],
				In:       "body",
				Type:     "string",
				Required: true,
			})
		}
	}
	return specs
}

func extractJSONErrorFields(m map[string]any) ([]ParamSpec, bool) {
	if errs, ok := m["errors"]; ok {
		if errMap, ok := errs.(map[string]any); ok {
			specs := make([]ParamSpec, 0, len(errMap))
			for field := range errMap {
				specs = append(specs, ParamSpec{Name: field, In: "body", Type: "string", Required: true})
			}
			return specs, len(specs) > 0
		}
	}
	return nil, false
}

// mergeParams appends any new params (by name) into *dst.
func mergeParams(dst *[]ParamSpec, src []ParamSpec) {
	seen := make(map[string]struct{}, len(*dst))
	for _, p := range *dst {
		seen[p.Name] = struct{}{}
	}
	for _, p := range src {
		if _, exists := seen[p.Name]; !exists {
			*dst = append(*dst, p)
			seen[p.Name] = struct{}{}
		}
	}
}

// schemaHint builds a compact description of known params for the prompt.
func (p *Probe) schemaHint(targetURL string) string {
	p.mu.RLock()
	s := p.schemas[endpointKey(targetURL)]
	p.mu.RUnlock()
	if s == nil || len(s.Params) == 0 {
		return ""
	}
	var names []string
	for _, param := range s.Params {
		names = append(names, param.Name)
	}
	return strings.Join(names, ", ")
}

// endpointKey normalises a URL to scheme+host+path for use as a map key.
func endpointKey(rawURL string) string {
	if idx := strings.Index(rawURL, "?"); idx != -1 {
		return rawURL[:idx]
	}
	return rawURL
}
