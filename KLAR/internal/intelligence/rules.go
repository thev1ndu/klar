package intelligence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// RuleFunc tries to produce a Suggestion for a failed request.
// Returns (suggestion, true) on match, (nil, false) if the rule does not apply.
type RuleFunc func(req *FailedRequest) (*Suggestion, bool)

// DefaultRules is the ordered list of rule-based correction strategies.
// Rules run before the Analyst; first match with sufficient confidence wins.
var DefaultRules = []RuleFunc{
	ruleContentType,
	ruleRenameMissingField,
	ruleRemoveExtraField,
	ruleTypeCoercion,
}

// fieldAliases maps canonical API field names to common client-side synonyms.
var fieldAliases = map[string][]string{
	"user_email":   {"email"},
	"user_id":      {"id", "userId", "user"},
	"username":     {"name", "user_name"},
	"login":        {"username", "user_name"},
	"phone_number": {"phone", "mobile"},
	"first_name":   {"firstName", "fname"},
	"last_name":    {"lastName", "lname"},
}

// ruleContentType fixes a 415 by setting the Content-Type header.
func ruleContentType(req *FailedRequest) (*Suggestion, bool) {
	if req.StatusCode != 415 {
		return nil, false
	}
	headers := req.RequestHeaders.Clone()
	headers.Set("Content-Type", "application/json")
	return &Suggestion{
		NewBody:    req.RequestBody,
		NewHeaders: headers,
		Source:     "rules",
		Confidence: 0.9,
	}, true
}

// ruleRenameMissingField detects "missing field X" errors and renames a known
// alias in the request body to the expected field name.
func ruleRenameMissingField(req *FailedRequest) (*Suggestion, bool) {
	if req.StatusCode != 400 && req.StatusCode != 422 {
		return nil, false
	}
	errorStr := strings.ToLower(string(req.ErrorBody))
	if !strings.Contains(errorStr, "missing") && !strings.Contains(errorStr, "required") {
		return nil, false
	}

	var body map[string]interface{}
	if err := json.Unmarshal(req.RequestBody, &body); err != nil {
		return nil, false
	}

	for canonical, aliases := range fieldAliases {
		if strings.Contains(errorStr, canonical) {
			for _, alias := range aliases {
				if val, exists := body[alias]; exists {
					delete(body, alias)
					body[canonical] = val
					newBody, err := json.Marshal(body)
					if err != nil {
						return nil, false
					}
					return &Suggestion{
						NewBody:    newBody,
						NewHeaders: req.RequestHeaders,
						Source:     "rules",
						Confidence: 0.85,
					}, true
				}
			}
		}
	}
	return nil, false
}

// ruleRemoveExtraField removes a field the API says it does not expect.
func ruleRemoveExtraField(req *FailedRequest) (*Suggestion, bool) {
	if req.StatusCode != 400 && req.StatusCode != 422 {
		return nil, false
	}
	errorStr := strings.ToLower(string(req.ErrorBody))
	if !strings.Contains(errorStr, "unexpected field") && !strings.Contains(errorStr, "unknown field") {
		return nil, false
	}

	var body map[string]interface{}
	if err := json.Unmarshal(req.RequestBody, &body); err != nil {
		return nil, false
	}

	fieldName := extractQuotedWord(errorStr)
	if fieldName == "" {
		return nil, false
	}
	if _, exists := body[fieldName]; !exists {
		return nil, false
	}

	delete(body, fieldName)
	newBody, err := json.Marshal(body)
	if err != nil {
		return nil, false
	}
	return &Suggestion{
		NewBody:    newBody,
		NewHeaders: req.RequestHeaders,
		Source:     "rules",
		Confidence: 0.85,
	}, true
}

// ruleTypeCoercion fixes basic type mismatches (string ↔ int).
func ruleTypeCoercion(req *FailedRequest) (*Suggestion, bool) {
	if req.StatusCode != 400 && req.StatusCode != 422 {
		return nil, false
	}
	errorStr := strings.ToLower(string(req.ErrorBody))
	if !strings.Contains(errorStr, "expected integer") && !strings.Contains(errorStr, "expected string") {
		return nil, false
	}

	var body map[string]interface{}
	if err := json.Unmarshal(req.RequestBody, &body); err != nil {
		return nil, false
	}

	changed := false
	if strings.Contains(errorStr, "expected integer") {
		for k, v := range body {
			if s, ok := v.(string); ok {
				var n json.Number
				if err := json.Unmarshal([]byte(s), &n); err == nil {
					body[k] = n
					changed = true
				}
			}
		}
	}
	if strings.Contains(errorStr, "expected string") {
		for k, v := range body {
			if _, ok := v.(string); !ok {
				body[k] = fmt.Sprintf("%v", v)
				changed = true
			}
		}
	}
	if !changed {
		return nil, false
	}

	newBody, err := json.Marshal(body)
	if err != nil {
		return nil, false
	}
	return &Suggestion{
		NewBody:    newBody,
		NewHeaders: req.RequestHeaders,
		Source:     "rules",
		Confidence: 0.75,
	}, true
}

// ── Prompt builders — shared by all Analyst providers ────────────────────────

// buildFixPrompt constructs the Analyst prompt for a self-healing rewrite.
func buildFixPrompt(req *FailedRequest) string {
	return fmt.Sprintf(
		"You are an API request repair assistant.\n\n"+
			"An HTTP %s request to %s failed with status %d.\n\n"+
			"Error response:\n%s\n\nOriginal request body:\n%s\n\n"+
			"Return ONLY a JSON object that is the corrected request body. "+
			"Do not explain. Do not wrap in markdown.",
		req.Method, req.TargetURL, req.StatusCode,
		string(req.ErrorBody), string(req.RequestBody),
	)
}

// buildResolvePrompt constructs the Analyst prompt for NL intent resolution.
func buildResolvePrompt(intent, targetURL string) string {
	return fmt.Sprintf(
		"You are an API parameter resolver.\n\n"+
			"Convert the following natural-language request into structured API parameters "+
			"for the endpoint: %s\n\n"+
			"Request: %q\n\n"+
			"Return ONLY a flat JSON object whose keys are the API parameter names and "+
			"values are the extracted values. Do not explain. Do not wrap in markdown.\n"+
			"Example: {\"q\": \"Colombo\", \"units\": \"metric\"}",
		targetURL, intent,
	)
}

// ── JSON helpers — shared utilities ──────────────────────────────────────────

// parseJSONBody attempts to parse a raw LLM response as a JSON object,
// stripping any markdown code fences if present.
func parseJSONBody(raw string) []byte {
	raw = strings.TrimSpace(raw)
	// Strip markdown code fences (```json ... ```)
	if strings.HasPrefix(raw, "```") {
		if end := strings.LastIndex(raw, "```"); end > 3 {
			raw = strings.TrimSpace(raw[strings.Index(raw, "\n")+1 : end])
		}
	}
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// parseParamMap parses a raw LLM response into a string→any parameter map.
func parseParamMap(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```") {
		if end := strings.LastIndex(raw, "```"); end > 3 {
			raw = strings.TrimSpace(raw[strings.Index(raw, "\n")+1 : end])
		}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("analyst returned non-JSON params: %w", err)
	}
	return m, nil
}

// jsonEqual reports whether two JSON byte slices are semantically equal.
func jsonEqual(a, b []byte) bool {
	var va, vb interface{}
	if err := json.Unmarshal(a, &va); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		return false
	}
	ra, _ := json.Marshal(va)
	rb, _ := json.Marshal(vb)
	return bytes.Equal(ra, rb)
}

// extractQuotedWord pulls the first single- or double-quoted token from s.
func extractQuotedWord(s string) string {
	for _, delim := range []byte{'"', '\''} {
		start := bytes.IndexByte([]byte(s), delim)
		if start == -1 {
			continue
		}
		end := bytes.IndexByte([]byte(s[start+1:]), delim)
		if end == -1 {
			continue
		}
		return s[start+1 : start+1+end]
	}
	return ""
}
