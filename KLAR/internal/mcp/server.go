package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"sync"
	"time"

	mcpruntime "github.com/thevindu/mcp-gateway/internal/runtime"
	"github.com/thevindu/mcp-gateway/internal/store"
)

// Server is the MCP control plane — an HTTP/JSON-RPC 2.0 server.
type Server struct {
	addr      string
	store     store.Store
	metrics   *mcpruntime.Metrics
	throttle  *mcpruntime.Throttle
	startTime time.Time

	mu      sync.Mutex
	fixes   []fixRecord
	httpSrv *http.Server
}

type fixRecord struct {
	Timestamp     time.Time `json:"timestamp"`
	TargetURL     string    `json:"target_url"`
	OriginalBody  string    `json:"original_body"`
	CorrectedBody string    `json:"corrected_body"`
	Source        string    `json:"source"`
	Confidence    float32   `json:"confidence"`
}

func NewServer(
	addr string,
	st store.Store,
	metrics *mcpruntime.Metrics,
	throttle *mcpruntime.Throttle,
) *Server {
	return &Server{
		addr:      addr,
		store:     st,
		metrics:   metrics,
		throttle:  throttle,
		startTime: time.Now(),
	}
}

// RecordFix appends a correction event to the in-memory fix log (capped at 100).
func (s *Server) RecordFix(ts time.Time, targetURL string, orig, corrected []byte, source string, conf float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fixes = append(s.fixes, fixRecord{
		Timestamp:     ts,
		TargetURL:     targetURL,
		OriginalBody:  string(orig),
		CorrectedBody: string(corrected),
		Source:        source,
		Confidence:    conf,
	})
	if len(s.fixes) > 100 {
		s.fixes = s.fixes[len(s.fixes)-100:]
	}
}

// Start launches the MCP HTTP server in a background goroutine.
func (s *Server) Start() {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("/health", s.handleHealth)

	s.httpSrv = &http.Server{Addr: s.addr, Handler: mux}
	go func() { _ = s.httpSrv.ListenAndServe() }()
}

// Stop gracefully shuts the server down.
func (s *Server) Stop(ctx context.Context) error {
	return s.httpSrv.Shutdown(ctx)
}

// ── JSON-RPC dispatcher ──────────────────────────────────────────────────────

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      interface{} `json:"id"`
	Result  interface{} `json:"result,omitempty"`
	Error   *rpcError   `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: -32700, Message: "parse error"},
		})
		return
	}

	var result interface{}
	var rpcErr *rpcError

	switch req.Method {
	case "resources/read":
		result, rpcErr = s.handleResourceRead(req.Params)
	default:
		rpcErr = &rpcError{Code: -32601, Message: "method not found"}
	}

	writeJSON(w, rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  result,
		Error:   rpcErr,
	})
}

func (s *Server) handleResourceRead(params json.RawMessage) (interface{}, *rpcError) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid params"}
	}

	var content interface{}
	switch p.URI {
	case "mcpgw://metrics":
		content = s.metricsResource()
	case "mcpgw://fixes":
		content = s.fixesResource()
	case "mcpgw://throttle":
		content = s.throttleResource()
	case "mcpgw://health":
		content = s.healthResource()
	default:
		return nil, &rpcError{Code: -32602, Message: "unknown resource URI: " + p.URI}
	}

	return map[string]interface{}{
		"contents": []map[string]interface{}{
			{"uri": p.URI, "mimeType": "application/json", "text": content},
		},
	}, nil
}

// ── Resource handlers ────────────────────────────────────────────────────────

func (s *Server) metricsResource() interface{} {
	return map[string]interface{}{
		"note": "use /metrics endpoint on port 9091 for Prometheus data",
		"store_size": s.store.Len(),
	}
}

func (s *Server) fixesResource() interface{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]fixRecord, len(s.fixes))
	copy(out, s.fixes)
	return out
}

func (s *Server) throttleResource() interface{} {
	return map[string]interface{}{
		"current_rps": s.throttle.CurrentRPS(),
	}
}

func (s *Server) healthResource() interface{} {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return map[string]interface{}{
		"status":          "ok",
		"uptime_seconds":  time.Since(s.startTime).Seconds(),
		"go_version":      runtime.Version(),
		"goroutines":      runtime.NumGoroutine(),
		"heap_alloc_mb":   mem.HeapAlloc / 1024 / 1024,
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.healthResource())
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
