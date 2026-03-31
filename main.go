// claude-gateway — Drop-in proxy that lets Claude Code talk to any LLM provider.
//
//	claude-gateway --provider hf --model Qwen/Qwen3-32B --token hf_xxx
//	claude-gateway --provider openrouter --model google/gemini-2.5-flash --token sk-or-xxx
//	claude-gateway --provider ollama --model qwen3:32b
//
// Then run Claude Code normally:
//
//	ANTHROPIC_BASE_URL=http://localhost:8788 ANTHROPIC_API_KEY=dummy claude
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

var version = "0.1.0"

func main() {
	provider := flag.String("provider", envOr("GATEWAY_PROVIDER", "hf"), "LLM provider: hf, openrouter, ollama")
	model := flag.String("model", "", "Model name (e.g. Qwen/Qwen3-32B, google/gemini-2.5-flash)")
	token := flag.String("token", "", "API token (or set HF_TOKEN / OPENROUTER_API_KEY / OLLAMA_TOKEN)")
	addr := flag.String("addr", envOr("GATEWAY_ADDR", ":8788"), "Listen address")
	showVersion := flag.Bool("version", false, "Show version")
	flag.Parse()

	if *showVersion {
		fmt.Println("claude-gateway", version)
		return
	}

	cfg := resolveConfig(*provider, *model, *token)

	http.DefaultClient.Timeout = 5 * time.Minute

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		proxyHandler(w, r, cfg)
	})

	printBanner(cfg, *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func printBanner(cfg providerConfig, addr string) {
	fmt.Println()
	fmt.Println("  ╔══════════════════════════════════════════╗")
	fmt.Println("  ║         claude-gateway v" + version + "            ║")
	fmt.Println("  ╚══════════════════════════════════════════╝")
	fmt.Printf("  Provider:  %s\n", cfg.name)
	fmt.Printf("  Model:     %s\n", cfg.model)
	fmt.Printf("  Endpoint:  %s\n", cfg.baseURL)
	fmt.Printf("  Listen:    http://localhost%s\n", addr)
	fmt.Println()
	fmt.Println("  Usage:")
	fmt.Printf("    ANTHROPIC_BASE_URL=http://localhost%s ANTHROPIC_API_KEY=dummy claude\n", addr)
	fmt.Println()
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
