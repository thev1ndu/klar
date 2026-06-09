package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/thevindu/mcp-gateway/internal/config"
	"github.com/thevindu/mcp-gateway/internal/intelligence"
	"github.com/thevindu/mcp-gateway/internal/mcp"
	"github.com/thevindu/mcp-gateway/internal/runtime"
	"github.com/thevindu/mcp-gateway/internal/store"
)

func main() {
	cfg := config.Load()
	setupLogger(cfg.LogLevel)

	// ── Learning store ────────────────────────────────────────────────────────
	st := store.New(cfg.MaxStoreEntries, cfg.StorePath)

	// ── LLM client ────────────────────────────────────────────────────────────
	llmClient, err := buildLLMClient(cfg)
	if err != nil {
		log.Fatalf("LLM client init: %v", err)
	}

	// ── Intelligence engine ────────────────────────────────────────────────────
	eng := intelligence.New(intelligence.DefaultRules, llmClient, cfg.MinConfidence)

	// ── Adaptive throttle ────────────────────────────────────────────────────
	throttle := runtime.NewThrottle(cfg.MaxRPS, cfg.MinRPS)

	// ── Prometheus metrics ───────────────────────────────────────────────────
	metrics := runtime.NewMetrics()

	// ── Proxy target — read from PROXY_TARGET env, fallback to a placeholder ──
	targetRaw := getEnv("PROXY_TARGET", "http://localhost:9999")
	targetURL, err := url.Parse(targetRaw)
	if err != nil {
		log.Fatalf("invalid PROXY_TARGET %q: %v", targetRaw, err)
	}

	// ── Interceptor (proxy + self-healing) ───────────────────────────────────
	interceptor := runtime.NewInterceptor(targetURL, eng, st, throttle, metrics)

	// ── MCP control plane ────────────────────────────────────────────────────
	mcpSrv := mcp.NewServer(":"+cfg.MCPPort, st, metrics, throttle)
	mcpSrv.Start()

	// Fan out correction events to the MCP server.
	go func() {
		for ev := range interceptor.Events() {
			mcpSrv.RecordFix(ev.Timestamp, ev.TargetURL, ev.OriginalBody, ev.CorrectedBody, ev.Source, ev.Confidence)
		}
	}()

	// ── Prometheus metrics endpoint ──────────────────────────────────────────
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		addr := ":" + cfg.MetricsPort
		log.Printf("metrics listening on %s", addr)
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Printf("metrics server: %v", err)
		}
	}()

	// ── Proxy server ─────────────────────────────────────────────────────────
	proxySrv := &http.Server{
		Addr:         ":" + cfg.ProxyPort,
		Handler:      interceptor,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
	}

	log.Printf("MCP Gateway starting — proxy :%s  mcp :%s  metrics :%s  target %s",
		cfg.ProxyPort, cfg.MCPPort, cfg.MetricsPort, targetRaw)

	go func() {
		if err := proxySrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("proxy server: %v", err)
		}
	}()

	// ── Graceful shutdown ────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("shutting down…")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_ = proxySrv.Shutdown(ctx)
	_ = mcpSrv.Stop(ctx)
	log.Println("stopped")
}

func buildLLMClient(cfg *config.Config) (intelligence.LLMClient, error) {
	switch cfg.LLMProvider {
	case "anthropic":
		return intelligence.NewAnthropicClient(cfg.AnthropicKey, cfg.LLMModel)
	case "noop", "":
		return intelligence.NewNoopClient(), nil
	default:
		return nil, fmt.Errorf("unknown LLM provider %q (supported: anthropic, noop)", cfg.LLMProvider)
	}
}

func setupLogger(level string) {
	prefix := "[mcp-gateway] "
	if level == "debug" {
		log.SetFlags(log.LstdFlags | log.Lshortfile)
	} else {
		log.SetFlags(log.LstdFlags)
	}
	log.SetPrefix(prefix)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
