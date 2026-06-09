package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	ProxyPort   string
	MCPPort     string
	MetricsPort string
	LogLevel    string

	MinConfidence   float32
	MaxStoreEntries int
	StorePath       string

	MaxRPS float64
	MinRPS float64

	LLMProvider   string
	LLMModel      string
	LLMTimeout    time.Duration
	AnthropicKey  string
	OpenAIKey     string
}

func Load() *Config {
	return &Config{
		ProxyPort:       getEnv("PROXY_PORT", "8080"),
		MCPPort:         getEnv("MCP_PORT", "9090"),
		MetricsPort:     getEnv("METRICS_PORT", "9091"),
		LogLevel:        getEnv("LOG_LEVEL", "info"),
		MinConfidence:   float32(getEnvFloat("MIN_CONFIDENCE", 0.5)),
		MaxStoreEntries: getEnvInt("MAX_STORE_ENTRIES", 10000),
		StorePath:       getEnv("STORE_PATH", "/data/fixes.json"),
		MaxRPS:          getEnvFloat("MAX_RPS", 1000),
		MinRPS:          getEnvFloat("MIN_RPS", 10),
		LLMProvider:     getEnv("LLM_PROVIDER", "noop"),
		LLMModel:        getEnv("LLM_MODEL", ""),
		LLMTimeout:      time.Duration(getEnvInt("LLM_TIMEOUT_MS", 5000)) * time.Millisecond,
		AnthropicKey:    getEnv("ANTHROPIC_API_KEY", ""),
		OpenAIKey:       getEnv("OPENAI_API_KEY", ""),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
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
