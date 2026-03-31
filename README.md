# claude-gateway

Drop-in proxy that lets **Claude Code** talk to any LLM provider. One binary, zero dependencies.

```
Claude Code ──→ claude-gateway ──→ HF Inference / OpenRouter / Ollama / LM Studio / llama.cpp
               (localhost:8788)
```

## Install

### From source (requires Go 1.21+)

```bash
go install github.com/lucasaugustodev/claude-gateway@latest
```

### Download binary

Grab the binary for your OS from [Releases](https://github.com/lucasaugustodev/claude-gateway/releases).

### Build from source

```bash
git clone https://github.com/lucasaugustodev/claude-gateway.git
cd claude-gateway
go build -o claude-gateway .
```

## Quick Start

### HuggingFace Inference (cloud, free tier available)

```bash
# Terminal 1
claude-gateway --provider hf --model Qwen/Qwen3-32B --token hf_YOUR_TOKEN

# Terminal 2
ANTHROPIC_BASE_URL=http://localhost:8788 ANTHROPIC_API_KEY=dummy claude
```

### OpenRouter (cloud, 300+ models)

```bash
# Terminal 1
claude-gateway --provider openrouter --model google/gemini-2.5-flash --token sk-or-YOUR_KEY

# Terminal 2
ANTHROPIC_BASE_URL=http://localhost:8788 ANTHROPIC_API_KEY=dummy claude
```

### Ollama (local, no API key needed)

```bash
# Make sure Ollama is running with a model
ollama pull qwen3:32b
ollama serve

# Terminal 1
claude-gateway --provider ollama --model qwen3:32b

# Terminal 2
ANTHROPIC_BASE_URL=http://localhost:8788 ANTHROPIC_API_KEY=dummy claude
```

### LM Studio (local, GUI)

LM Studio exposes an OpenAI-compatible server. Use the `ollama` provider and point to LM Studio's address:

```bash
# 1. Open LM Studio, load a model, start the server (default: http://localhost:1234)

# Terminal 1
claude-gateway --provider ollama --model your-model-name
# If LM Studio runs on a different port:
OLLAMA_BASE_URL=http://localhost:1234 claude-gateway --provider ollama --model your-model-name

# Terminal 2
ANTHROPIC_BASE_URL=http://localhost:8788 ANTHROPIC_API_KEY=dummy claude
```

### llama.cpp server (local, lightweight)

llama.cpp's `--api-oai` flag exposes an OpenAI-compatible endpoint:

```bash
# 1. Start llama.cpp server
./llama-server -m your-model.gguf --port 8080 --api-oai

# Terminal 1
OLLAMA_BASE_URL=http://localhost:8080 claude-gateway --provider ollama --model any

# Terminal 2
ANTHROPIC_BASE_URL=http://localhost:8788 ANTHROPIC_API_KEY=dummy claude
```

### Any OpenAI-compatible server

The `ollama` provider works with **any server** that implements `/v1/chat/completions`:

```bash
OLLAMA_BASE_URL=http://your-server:port claude-gateway --provider ollama --model your-model
```

This includes: vLLM, TGI, LocalAI, Jan, GPT4All, text-generation-webui (with `--api`), and more.

## Configuration

### CLI flags

| Flag | Description | Default |
|------|-------------|---------|
| `--provider` | `hf`, `openrouter`, or `ollama` | `hf` |
| `--model` | Model name for the provider | provider default |
| `--token` | API token | from env var |
| `--addr` | Listen address | `:8788` |

### Environment variables

| Variable | Provider | Description |
|----------|----------|-------------|
| `HF_TOKEN` | hf | HuggingFace API token |
| `HF_MODEL` | hf | Model (default: `Qwen/Qwen3-32B`) |
| `HF_BASE_URL` | hf | API endpoint |
| `OPENROUTER_API_KEY` | openrouter | OpenRouter API key |
| `OPENROUTER_MODEL` | openrouter | Model (default: `google/gemini-2.5-flash`) |
| `OPENROUTER_BASE_URL` | openrouter | API endpoint |
| `OLLAMA_MODEL` | ollama | Model (default: `qwen3:32b`) |
| `OLLAMA_BASE_URL` | ollama | Server endpoint (default: `http://localhost:11434`) |
| `GATEWAY_ADDR` | all | Listen address (default: `:8788`) |

## How it works

Claude Code uses the Anthropic Messages API (`/v1/messages`). The gateway:

1. Receives requests in **Anthropic format** (tool_use blocks, system arrays, etc.)
2. Translates to **OpenAI chat completions format** (tool_calls, system messages)
3. Forwards to the configured provider
4. Translates the response back to **Anthropic format**
5. Streams SSE events in the exact format Claude Code expects

All Claude Code features work through the gateway: tools, agents, coordinator mode, skills, memory, slash commands, etc.

```
┌─────────────┐     Anthropic API      ┌─────────────────┐     OpenAI API      ┌──────────────┐
│ Claude Code  │ ──────────────────────→│  claude-gateway  │───────────────────→│   Provider    │
│   (real)     │ ←──────────────────────│  (localhost)     │←───────────────────│  (any LLM)   │
└─────────────┘   tool_use, SSE stream  └─────────────────┘  tool_calls, SSE   └──────────────┘
```

## Recommended models

### For coding tasks (best tool calling)

| Provider | Model | Notes |
|----------|-------|-------|
| OpenRouter | `google/gemini-2.5-flash` | Fast, cheap, great tool calling |
| OpenRouter | `google/gemini-2.5-pro` | Strongest, slower |
| HF Inference | `Qwen/Qwen3-32B` | Good balance |
| HF Inference | `Qwen/Qwen2.5-Coder-32B-Instruct` | Code specialist |
| Ollama | `qwen3:32b` | Best local (24GB+ VRAM) |
| Ollama | `qwen3:8b` | Lighter local option |

### Other good options

| Provider | Model | Notes |
|----------|-------|-------|
| OpenRouter | `deepseek/deepseek-chat-v3` | Strong coder |
| OpenRouter | `meta-llama/llama-4-maverick` | Open source |
| OpenRouter | `anthropic/claude-sonnet-4` | Use Claude via OpenRouter |
| HF Inference | `meta-llama/Llama-3.3-70B-Instruct` | Strong general |
| Ollama | `llama3.3:70b` | Local powerhouse (48GB+) |
| Ollama | `deepseek-coder-v2:16b` | Lightweight coder |

## Tips

- **80 tools**: Claude Code sends ~80 tool definitions. Models with small context windows may struggle. Use models with 32K+ context.
- **Thinking tags**: Qwen3 outputs `<think>` tags by default. This is normal — Claude Code will display the final answer.
- **Windows**: Set env vars with `set` instead of `export`:
  ```cmd
  set ANTHROPIC_BASE_URL=http://localhost:8788
  set ANTHROPIC_API_KEY=dummy
  claude
  ```
- **Permanent config**: Add to your shell profile (`~/.bashrc`, `~/.zshrc`):
  ```bash
  export ANTHROPIC_BASE_URL=http://localhost:8788
  export ANTHROPIC_API_KEY=dummy
  ```

## Limitations

- **Thinking mode**: Anthropic-specific. Other providers may have their own (Qwen3's `<think>`, DeepSeek's reasoning).
- **Prompt caching**: Anthropic-specific, `cache_control` fields are silently ignored.
- **Token counting**: Usage numbers come from the provider, not Anthropic's tokenizer.
- **Extended thinking budget**: The `thinking.budget_tokens` parameter is ignored for non-Anthropic providers.

## License

MIT
