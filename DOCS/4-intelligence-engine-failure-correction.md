# 4 — Intelligence Engine: Failure Correction

## What This Component Does

The **Intelligence Engine** takes a failed request + error response and returns a `Suggestion` — a corrected request body/headers that is more likely to succeed. It runs two strategies in order:

```
1. Learning store lookup  → instant (no latency)
2. Rule-based heuristics  → fast (~1ms)
3. LLM call               → slow (~500–2000ms, only if rules fail)
```

If none of the strategies produce a suggestion, it returns `nil` and the original error is surfaced to the caller.

## Package: `internal/intelligence`

### Files

| File | Responsibility |
|---|---|
| `engine.go` | Orchestrates the three-stage pipeline |
| `rules.go` | Deterministic rewrite strategies |
| `llm.go` | Provider-agnostic LLM client |

### Engine (`engine.go`)

```go
type Engine interface {
    Suggest(ctx context.Context, req *FailedRequest) (*Suggestion, error)
}

type FailedRequest struct {
    OriginalURL     string
    Method          string
    RequestHeaders  http.Header
    RequestBody     []byte      // original JSON body
    StatusCode      int
    ErrorBody       []byte      // error response from API
}

type Suggestion struct {
    NewBody     []byte
    NewHeaders  http.Header
    Source      string   // "cache" | "rules" | "llm"
    Confidence  float32  // 0.0–1.0
    CacheKey    string   // used to store/retrieve from learning store
}
```

### Rules Engine (`rules.go`)

Deterministic strategies applied in order. First match wins.

#### Rule 1 — Missing field rename
```
Pattern:  error body contains `"missing field" + fieldName`
Action:   if requestBody has a key that is a common alias of fieldName, rename it
Aliases:  {"email": "user_email", "id": "user_id", "name": "username", ...}
```

#### Rule 2 — Extra field removal
```
Pattern:  error body contains `"unexpected field" + fieldName`
Action:   remove that key from the request JSON
```

#### Rule 3 — Type coercion
```
Pattern:  error body contains `"expected integer"` or `"expected string"`
Action:   cast the field value to the expected type
```

#### Rule 4 — Header normalisation
```
Pattern:  status 415 (Unsupported Media Type)
Action:   set Content-Type: application/json
```

Each rule is a function with signature:
```go
type RuleFunc func(req *FailedRequest) (*Suggestion, bool)
```

Rules are registered in a slice and tried in order. This makes adding new rules trivial.

### LLM Client (`llm.go`)

Called only when all rules return `(nil, false)`.

```go
type LLMClient interface {
    Complete(ctx context.Context, prompt string) (string, error)
}
```

Two implementations are provided:
- `AnthropicClient` — calls `claude-haiku-4-5-20251001` (fast and cheap)
- `NoopClient` — returns empty string; used in tests and when no API key is set

**Prompt template:**
```
You are an API request repair assistant.

An HTTP {{METHOD}} request to {{URL}} failed with status {{STATUS}}.

Error response:
{{ERROR_BODY}}

Original request body:
{{REQUEST_BODY}}

Return ONLY a JSON object that is the corrected request body.
Do not explain. Do not wrap in markdown.
```

**Guardrails:**
- Response is parsed as JSON. If parsing fails → treated as no suggestion.
- If the corrected body is identical to the original → treated as no suggestion.
- LLM call has a 5-second context deadline to avoid blocking the caller.

## Confidence Scoring

| Source | Confidence |
|---|---|
| Cache hit | 1.0 |
| Rule match | 0.85 |
| LLM | 0.65 |

Suggestions below `0.5` are discarded. The threshold is configurable via `MIN_CONFIDENCE` env var.

## Adding New Rules

Add a function to `rules.go` and append it to the `DefaultRules` slice:

```go
var DefaultRules = []RuleFunc{
    ruleRenameMissingField,
    ruleRemoveExtraField,
    ruleTypeCoercion,
    ruleContentType,
    // add yours here
}
```

No other changes needed.
