package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/thevindu/mcp-gateway/internal/intelligence"
	"github.com/thevindu/mcp-gateway/internal/store"
)

// correctionEvent is emitted after a successful self-healing retry.
type correctionEvent struct {
	Timestamp     time.Time `json:"timestamp"`
	TargetURL     string    `json:"target_url"`
	OriginalBody  []byte    `json:"original_body"`
	CorrectedBody []byte    `json:"corrected_body"`
	Source        string    `json:"source"`
	Confidence    float32   `json:"confidence"`
}

// Interceptor is an http.Handler that proxies requests and performs
// self-healing on correctable failures.
//
// When a Probe is attached, the Interceptor additionally:
//   - Resolves natural-language intent requests before forwarding them.
//   - Feeds error responses back to the Probe so it can learn the API schema.
type Interceptor struct {
	proxy    *httputil.ReverseProxy
	engine   intelligence.Engine
	probe    *intelligence.Probe // nil when intelligence is disabled
	store    store.Store
	throttle *Throttle
	metrics  *Metrics
	events   chan correctionEvent
}

// NewInterceptor builds an Interceptor that forwards requests to target.
// Pass a non-nil probe to enable NL intent resolution and schema learning.
func NewInterceptor(
	target *url.URL,
	eng intelligence.Engine,
	probe *intelligence.Probe,
	st store.Store,
	throttle *Throttle,
	metrics *Metrics,
) *Interceptor {
	proxy := httputil.NewSingleHostReverseProxy(target)
	return &Interceptor{
		proxy:    proxy,
		engine:   eng,
		probe:    probe,
		store:    st,
		throttle: throttle,
		metrics:  metrics,
		events:   make(chan correctionEvent, 256),
	}
}

// Events returns a channel of correction events for the MCP control plane.
func (i *Interceptor) Events() <-chan correctionEvent { return i.events }

func (i *Interceptor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !i.throttle.Allow() {
		i.metrics.ThrottleRejections.Inc()
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	i.metrics.RequestsTotal.Inc()

	// Buffer the request body so it can be replayed on retry.
	var reqBody []byte
	if r.Body != nil {
		var err error
		reqBody, err = io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "failed to read request body", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(reqBody))
	}

	// ── Natural-language intent resolution ───────────────────────────────────
	// When the request carries a plain-text intent (e.g. "get the weather of
	// colombo") the Probe converts it to structured parameters before the first
	// attempt, so the target API receives a well-formed call.
	if i.probe != nil && isIntentRequest(r, reqBody) {
		resolved, err := i.probe.ResolveIntent(r.Context(), string(reqBody), r.URL.String())
		if err == nil && len(resolved) > 0 {
			reqBody, r = applyResolvedParams(r, resolved, reqBody)
		}
	}

	// ── First attempt ────────────────────────────────────────────────────────
	rec := &responseRecorder{header: make(http.Header), code: 200}
	i.proxy.ServeHTTP(rec, r)

	if !isCorrectableFailure(rec.code) {
		i.throttle.RecordResult(rec.code < 400)
		if rec.code >= 400 {
			i.metrics.FailuresTotal.Inc()
		}
		rec.writeTo(w)
		return
	}

	i.metrics.FailuresTotal.Inc()

	// Feed the error to the Probe so it can enrich the endpoint schema.
	if i.probe != nil {
		i.probe.Learn(r.URL.String(), rec.body.Bytes())
	}

	// ── Learning store cache ─────────────────────────────────────────────────
	fields := jsonFields(reqBody)
	cacheKey := store.CacheKey(r.URL.String(), r.Method, fields)
	if entry, ok := i.store.Get(cacheKey); ok {
		i.retryWithBody(w, r, reqBody, entry.CorrectedBody, r.Header,
			correctionEvent{
				TargetURL:     r.URL.String(),
				OriginalBody:  reqBody,
				CorrectedBody: entry.CorrectedBody,
				Source:        "cache",
				Confidence:    entry.Confidence,
			})
		return
	}

	// ── Intelligence engine (rules → Analyst) ────────────────────────────────
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	suggestion, err := i.engine.Suggest(ctx, &intelligence.FailedRequest{
		TargetURL:      r.URL.String(),
		Method:         r.Method,
		RequestHeaders: r.Header,
		RequestBody:    reqBody,
		StatusCode:     rec.code,
		ErrorBody:      rec.body.Bytes(),
	})
	i.metrics.RetryLatency.Observe(time.Since(start).Seconds())

	if err != nil || suggestion == nil {
		i.throttle.RecordResult(false)
		rec.writeTo(w)
		return
	}

	newHeaders := suggestion.NewHeaders
	if newHeaders == nil {
		newHeaders = r.Header
	}

	ev := correctionEvent{
		TargetURL:     r.URL.String(),
		OriginalBody:  reqBody,
		CorrectedBody: suggestion.NewBody,
		Source:        suggestion.Source,
		Confidence:    suggestion.Confidence,
	}
	i.retryWithBody(w, r, reqBody, suggestion.NewBody, newHeaders, ev)

	i.store.Put(cacheKey, &store.Entry{
		Key:           cacheKey,
		TargetURL:     r.URL.String(),
		OriginalBody:  reqBody,
		CorrectedBody: suggestion.NewBody,
		Source:        suggestion.Source,
		Confidence:    suggestion.Confidence,
	})
}

func (i *Interceptor) retryWithBody(
	w http.ResponseWriter,
	r *http.Request,
	_, newBody []byte,
	headers http.Header,
	ev correctionEvent,
) {
	retryReq := r.Clone(r.Context())
	retryReq.Body = io.NopCloser(bytes.NewReader(newBody))
	retryReq.ContentLength = int64(len(newBody))
	retryReq.Header = headers

	rec2 := &responseRecorder{header: make(http.Header), code: 200}
	i.proxy.ServeHTTP(rec2, retryReq)

	success := rec2.code < 400
	i.throttle.RecordResult(success)

	if success {
		i.metrics.CorrectionsTotal.Inc()
		ev.Timestamp = time.Now()
		select {
		case i.events <- ev:
		default:
		}
	}
	rec2.writeTo(w)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// isIntentRequest returns true when the request is carrying a natural-language
// description rather than a structured API payload.
//
// Detection rules (any one is sufficient):
//   - Header  X-KLAR-Intent: true  (explicit opt-in)
//   - Content-Type is text/plain  (or absent for GET with a text body)
//   - Body is non-empty and not valid JSON
func isIntentRequest(r *http.Request, body []byte) bool {
	if r.Header.Get("X-KLAR-Intent") == "true" {
		return true
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/plain") {
		return true
	}
	return len(body) > 0 && !json.Valid(body)
}

// applyResolvedParams rewrites the request with the Analyst-resolved params.
// GET/HEAD/DELETE → query string; others → JSON body.
func applyResolvedParams(r *http.Request, params map[string]any, _ []byte) ([]byte, *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodDelete:
		q := r.URL.Query()
		for k, v := range params {
			q.Set(k, fmt.Sprintf("%v", v))
		}
		r2 := r.Clone(r.Context())
		r2.URL.RawQuery = q.Encode()
		r2.Header.Del("X-KLAR-Intent")
		return nil, r2
	default:
		b, err := json.Marshal(params)
		if err != nil {
			return nil, r
		}
		r2 := r.Clone(r.Context())
		r2.Body = io.NopCloser(bytes.NewReader(b))
		r2.ContentLength = int64(len(b))
		r2.Header.Set("Content-Type", "application/json")
		r2.Header.Del("X-KLAR-Intent")
		return b, r2
	}
}

// isCorrectableFailure returns true for status codes the engine can attempt to fix.
func isCorrectableFailure(code int) bool {
	switch code {
	case 400, 415, 422:
		return true
	}
	return false
}

// jsonFields returns the top-level keys of a JSON object body.
func jsonFields(body []byte) []string {
	var m map[string]interface{}
	if err := json.Unmarshal(body, &m); err != nil {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// responseRecorder captures an HTTP response for inspection.
type responseRecorder struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (r *responseRecorder) Header() http.Header         { return r.header }
func (r *responseRecorder) WriteHeader(code int)        { r.code = code }
func (r *responseRecorder) Write(b []byte) (int, error) { return r.body.Write(b) }

func (r *responseRecorder) writeTo(w http.ResponseWriter) {
	for k, vs := range r.header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(r.code)
	_, _ = w.Write(r.body.Bytes())
}
