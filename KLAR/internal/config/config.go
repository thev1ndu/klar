package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds every tunable value for the KLAR runtime, loaded from
// environment variables so the same binary works in Docker and bare-metal.
type Config struct {
	// ── Networking ───────────────────────────────────────────────────────────
	ProxyPort   string
	MCPPort     string
	MetricsPort string
	LogLevel    string

	// ── Intelligence (Cortex) ────────────────────────────────────────────────
	// IntelligenceEnabled controls the entire Cortex layer — rules, Analyst,
	// and Probe. Set to false to run KLAR as a plain proxy (useful for
	// side-by-side demos or when API keys are unavailable).
	IntelligenceEnabled bool

	MinConfidence   float32
	MaxStoreEntries int
	StorePath       string

	// ── AI provider ──────────────────────────────────────────────────────────
	// LLMProvider selects the backing Analyst: "anthropic" | "openai" | "gemini" | "noop"
	LLMProvider  string
	LLMModel     string
	LLMTimeout   time.Duration
	AnthropicKey string
	OpenAIKey    string
	GeminiKey    string

	// ── Adaptive throttle ────────────────────────────────────────────────────
	MaxRPS float64
	MinRPS float64
}

func Load() *Config {
	return &Config{
		ProxyPort:   getEnv("PROXY_PORT", "8080"),
		MCPPort:     getEnv("MCP_PORT", "9090"),
		MetricsPort: getEnv("METRICS_PORT", "9091"),
		LogLevel:    getEnv("LOG_LEVEL", "info"),

		IntelligenceEnabled: getEnvBool("INTELLIGENCE_ENABLED", true),

		MinConfidence:   float32(getEnvFloat("MIN_CONFIDENCE", 0.5)),
		MaxStoreEntries: getEnvInt("MAX_STORE_ENTRIES", 10000),
		StorePath:       getEnv("STORE_PATH", "/data/fixes.json"),

		LLMProvider:  getEnv("LLM_PROVIDER", "noop"),
		LLMModel:     getEnv("LLM_MODEL", ""),
		LLMTimeout:   time.Duration(getEnvInt("LLM_TIMEOUT_MS", 5000)) * time.Millisecond,
		AnthropicKey: getEnv("ANTHROPIC_API_KEY", ""),
		OpenAIKey:    getEnv("OPENAI_API_KEY", ""),
		GeminiKey:    getEnv("GEMINI_API_KEY", ""),

		MaxRPS: getEnvFloat("MAX_RPS", 1000),
		MinRPS: getEnvFloat("MIN_RPS", 10),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}
