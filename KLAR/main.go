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

	// ── Intelligence (Cortex) — optional, toggled by INTELLIGENCE_ENABLED ────
	var eng intelligence.Engine
	var probe *intelligence.Probe

	if cfg.IntelligenceEnabled {
		analyst, err := buildAnalyst(cfg)
		if err != nil {
			log.Fatalf("Analyst init: %v", err)
		}
		eng = intelligence.New(intelligence.DefaultRules, analyst, cfg.MinConfidence)
		probe = intelligence.NewProbe(analyst)
		log.Printf("intelligence enabled (provider: %s)", cfg.LLMProvider)
	} else {
		eng = intelligence.NewNoop()
		log.Printf("intelligence disabled — running as plain proxy")
	}

	// ── Adaptive throttle ─────────────────────────────────────────────────────
	throttle := runtime.NewThrottle(cfg.MaxRPS, cfg.MinRPS)

	// ── Prometheus metrics ────────────────────────────────────────────────────
	metrics := runtime.NewMetrics()

	// ── Proxy target ──────────────────────────────────────────────────────────
	targetRaw := getEnv("PROXY_TARGET", "http://localhost:9999")
	targetURL, err := url.Parse(targetRaw)
	if err != nil {
		log.Fatalf("invalid PROXY_TARGET %q: %v", targetRaw, err)
	}

	// ── Interceptor (proxy + self-healing + intent resolution) ───────────────
	interceptor := runtime.NewInterceptor(targetURL, eng, probe, st, throttle, metrics)

	// ── MCP control plane ─────────────────────────────────────────────────────
	mcpSrv := mcp.NewServer(":"+cfg.MCPPort, st, metrics, throttle)
	mcpSrv.Start()

	go func() {
		for ev := range interceptor.Events() {
			mcpSrv.RecordFix(ev.Timestamp, ev.TargetURL, ev.OriginalBody, ev.CorrectedBody, ev.Source, ev.Confidence)
		}
	}()

	// ── Prometheus metrics endpoint ───────────────────────────────────────────
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		addr := ":" + cfg.MetricsPort
		log.Printf("metrics listening on %s", addr)
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Printf("metrics server: %v", err)
		}
	}()

	// ── Proxy server ──────────────────────────────────────────────────────────
	proxySrv := &http.Server{
		Addr:         ":" + cfg.ProxyPort,
		Handler:      interceptor,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
	}

	log.Printf("KLAR starting — proxy :%s  mcp :%s  metrics :%s  target %s",
		cfg.ProxyPort, cfg.MCPPort, cfg.MetricsPort, targetRaw)

	go func() {
		if err := proxySrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("proxy server: %v", err)
		}
	}()

	// ── Graceful shutdown ──────────────────────────────────────────────────────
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

// buildAnalyst creates the configured AI provider Analyst.
// Supported values for LLM_PROVIDER: anthropic | openai | gemini | noop
func buildAnalyst(cfg *config.Config) (intelligence.Analyst, error) {
	switch cfg.LLMProvider {
	case "anthropic":
		return intelligence.NewAnthropicAnalyst(cfg.AnthropicKey, cfg.LLMModel)
	case "openai":
		return intelligence.NewOpenAIAnalyst(cfg.OpenAIKey, cfg.LLMModel)
	case "gemini":
		return intelligence.NewGeminiAnalyst(cfg.GeminiKey, cfg.LLMModel)
	case "noop", "":
		return intelligence.NewNoopAnalyst(), nil
	default:
		return nil, fmt.Errorf("unknown LLM_PROVIDER %q (supported: anthropic, openai, gemini, noop)", cfg.LLMProvider)
	}
}

func setupLogger(level string) {
	if level == "debug" {
		log.SetFlags(log.LstdFlags | log.Lshortfile)
	} else {
		log.SetFlags(log.LstdFlags)
	}
	log.SetPrefix("[klar] ")
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
