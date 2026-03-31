package main

import (
	"fmt"
	"os"
)

type providerConfig struct {
	name    string // hf, openrouter, ollama
	baseURL string
	token   string
	model   string
}

var defaultModels = map[string]string{
	"hf":         "Qwen/Qwen3-32B",
	"openrouter": "google/gemini-2.5-flash",
	"ollama":     "qwen3:32b",
}

var defaultBaseURLs = map[string]string{
	"hf":         "https://router.huggingface.co",
	"openrouter": "https://openrouter.ai/api",
	"ollama":     "http://localhost:11434",
}

func resolveConfig(provider, model, token string) providerConfig {
	cfg := providerConfig{name: provider}

	// Base URL
	switch provider {
	case "hf":
		cfg.baseURL = envOr("HF_BASE_URL", defaultBaseURLs["hf"])
	case "openrouter":
		cfg.baseURL = envOr("OPENROUTER_BASE_URL", defaultBaseURLs["openrouter"])
	case "ollama":
		cfg.baseURL = envOr("OLLAMA_BASE_URL", defaultBaseURLs["ollama"])
	default:
		fmt.Fprintf(os.Stderr, "Unknown provider: %s (use hf, openrouter, ollama)\n", provider)
		os.Exit(1)
	}

	// Token
	if token != "" {
		cfg.token = token
	} else {
		switch provider {
		case "hf":
			cfg.token = envOr("HF_TOKEN", os.Getenv("HF_API_KEY"))
		case "openrouter":
			cfg.token = envOr("OPENROUTER_API_KEY", os.Getenv("OPENROUTER_TOKEN"))
		case "ollama":
			cfg.token = os.Getenv("OLLAMA_TOKEN") // optional for ollama
		}
	}

	if cfg.token == "" && provider != "ollama" {
		fmt.Fprintf(os.Stderr, "ERROR: No API token. Use --token or set the environment variable.\n")
		fmt.Fprintf(os.Stderr, "  hf:         HF_TOKEN\n")
		fmt.Fprintf(os.Stderr, "  openrouter: OPENROUTER_API_KEY\n")
		os.Exit(1)
	}

	// Model
	if model != "" {
		cfg.model = model
	} else {
		switch provider {
		case "hf":
			cfg.model = envOr("HF_MODEL", defaultModels["hf"])
		case "openrouter":
			cfg.model = envOr("OPENROUTER_MODEL", defaultModels["openrouter"])
		case "ollama":
			cfg.model = envOr("OLLAMA_MODEL", defaultModels["ollama"])
		}
	}

	return cfg
}
