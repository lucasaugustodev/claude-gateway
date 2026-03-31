package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

// ---------------------------------------------------------------------------
// HTTP handler — all routes hit here
// ---------------------------------------------------------------------------

func proxyHandler(w http.ResponseWriter, r *http.Request, cfg providerConfig) {
	if r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"status": "ok", "provider": cfg.name, "model": cfg.model,
			"version": version,
		})
		return
	}

	if r.Method != "POST" {
		writeError(w, 405, "method_not_allowed", "POST required")
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, 400, "invalid_request", "cannot read body")
		return
	}

	var req anthropicRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, 400, "invalid_request", "invalid JSON: "+err.Error())
		return
	}

	log.Printf("→ %s model=%s→%s tools=%d stream=%v",
		r.URL.Path, req.Model, mapModel(req.Model, cfg), len(req.Tools), req.Stream)

	if req.Stream {
		handleStream(w, req, cfg)
	} else {
		handleSync(w, req, cfg)
	}
}

// ---------------------------------------------------------------------------
// Call upstream provider
// ---------------------------------------------------------------------------

func callProvider(cfg providerConfig, body []byte) (*http.Response, error) {
	var url string
	switch cfg.name {
	case "ollama":
		url = cfg.baseURL + "/v1/chat/completions"
	default:
		url = cfg.baseURL + "/v1/chat/completions"
	}

	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	if cfg.token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.token)
	}

	// OpenRouter-specific headers
	if cfg.name == "openrouter" {
		req.Header.Set("HTTP-Referer", "https://github.com/lucasaugustodev/claude-gateway")
		req.Header.Set("X-Title", "claude-gateway")
	}

	return http.DefaultClient.Do(req)
}

// ---------------------------------------------------------------------------
// Non-streaming
// ---------------------------------------------------------------------------

func handleSync(w http.ResponseWriter, req anthropicRequest, cfg providerConfig) {
	oaiReq := buildOpenAIReq(req, cfg, false)
	body, _ := json.Marshal(oaiReq)

	resp, err := callProvider(cfg, body)
	if err != nil {
		writeError(w, 502, "upstream_error", err.Error())
		return
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		writeError(w, resp.StatusCode, "upstream_error", string(respBody))
		return
	}

	var oaiResp openaiResponse
	if err := json.Unmarshal(respBody, &oaiResp); err != nil {
		writeError(w, 500, "parse_error", err.Error())
		return
	}

	anthResp := convertResponse(oaiResp, cfg.model)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("request-id", anthResp.ID)
	json.NewEncoder(w).Encode(anthResp)
}

// ---------------------------------------------------------------------------
// Streaming — collect OpenAI SSE chunks, emit Anthropic SSE events
// ---------------------------------------------------------------------------

func handleStream(w http.ResponseWriter, req anthropicRequest, cfg providerConfig) {
	oaiReq := buildOpenAIReq(req, cfg, true)
	body, _ := json.Marshal(oaiReq)

	resp, err := callProvider(cfg, body)
	if err != nil {
		writeError(w, 502, "upstream_error", err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		errBody, _ := io.ReadAll(resp.Body)
		writeError(w, resp.StatusCode, "upstream_error", string(errBody))
		return
	}

	// Accumulate chunks
	var fullText strings.Builder
	type tcAccum struct {
		ID   string
		Name string
		Args strings.Builder
	}
	toolCalls := map[int]*tcAccum{}
	var finishReason string
	promptTok, compTok := 0, 0
	msgID := ""

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := line[6:]
		if data == "[DONE]" {
			break
		}

		var chunk openaiChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if msgID == "" {
			msgID = chunk.ID
		}
		if chunk.Usage != nil {
			promptTok = chunk.Usage.PromptTokens
			compTok = chunk.Usage.CompletionTokens
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		c := chunk.Choices[0]
		if c.Delta.Content != "" {
			fullText.WriteString(c.Delta.Content)
		}
		for _, tc := range c.Delta.ToolCalls {
			acc, ok := toolCalls[tc.Index]
			if !ok {
				acc = &tcAccum{ID: tc.ID, Name: tc.Function.Name}
				toolCalls[tc.Index] = acc
			}
			if tc.ID != "" {
				acc.ID = tc.ID
			}
			if tc.Function.Name != "" {
				acc.Name = tc.Function.Name
			}
			acc.Args.WriteString(tc.Function.Arguments)
		}
		if c.FinishReason != nil {
			finishReason = *c.FinishReason
		}
	}

	// Build content blocks
	var blocks []map[string]interface{}
	if fullText.Len() > 0 {
		blocks = append(blocks, map[string]interface{}{"type": "text", "text": fullText.String()})
	}
	hasTC := len(toolCalls) > 0
	for i := 0; i < len(toolCalls); i++ {
		tc := toolCalls[i]
		var input interface{}
		if err := json.Unmarshal([]byte(tc.Args.String()), &input); err != nil {
			input = map[string]interface{}{"raw": tc.Args.String()}
		}
		blocks = append(blocks, map[string]interface{}{
			"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": input,
		})
	}
	if len(blocks) == 0 {
		blocks = []map[string]interface{}{{"type": "text", "text": ""}}
	}

	stopReason := "end_turn"
	if hasTC || finishReason == "tool_calls" {
		stopReason = "tool_use"
	} else if finishReason == "length" {
		stopReason = "max_tokens"
	}

	// Emit Anthropic SSE
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)

	writeSSE(w, "message_start", map[string]interface{}{
		"type": "message_start",
		"message": map[string]interface{}{
			"id": msgID, "type": "message", "role": "assistant",
			"content": []interface{}{}, "model": cfg.model,
			"stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]int{"input_tokens": promptTok, "output_tokens": 0},
		},
	})
	flush(flusher)

	for i, block := range blocks {
		writeSSE(w, "content_block_start", map[string]interface{}{
			"type": "content_block_start", "index": i, "content_block": block,
		})

		if block["type"] == "text" {
			text := block["text"].(string)
			for j := 0; j < len(text); j += 80 {
				end := j + 80
				if end > len(text) {
					end = len(text)
				}
				writeSSE(w, "content_block_delta", map[string]interface{}{
					"type": "content_block_delta", "index": i,
					"delta": map[string]interface{}{"type": "text_delta", "text": text[j:end]},
				})
				flush(flusher)
			}
		} else if block["type"] == "tool_use" {
			inputBytes, _ := json.Marshal(block["input"])
			writeSSE(w, "content_block_delta", map[string]interface{}{
				"type": "content_block_delta", "index": i,
				"delta": map[string]interface{}{"type": "input_json_delta", "partial_json": string(inputBytes)},
			})
			flush(flusher)
		}

		writeSSE(w, "content_block_stop", map[string]interface{}{
			"type": "content_block_stop", "index": i,
		})
	}

	writeSSE(w, "message_delta", map[string]interface{}{
		"type":  "message_delta",
		"delta": map[string]interface{}{"stop_reason": stopReason, "stop_sequence": nil},
		"usage": map[string]int{"output_tokens": compTok},
	})
	writeSSE(w, "message_stop", map[string]interface{}{"type": "message_stop"})
	flush(flusher)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func writeSSE(w http.ResponseWriter, event string, data interface{}) {
	jsonBytes, _ := json.Marshal(data)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(jsonBytes))
}

func flush(f http.Flusher) {
	if f != nil {
		f.Flush()
	}
}

func writeError(w http.ResponseWriter, status int, errType, errMsg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"type": "error",
		"error": map[string]interface{}{
			"type":    errType,
			"message": errMsg,
		},
	})
}
