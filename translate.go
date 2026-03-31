package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ---------------------------------------------------------------------------
// Anthropic types (what Claude Code sends/expects)
// ---------------------------------------------------------------------------

type anthropicRequest struct {
	Model      string                   `json:"model"`
	MaxTokens  int                      `json:"max_tokens"`
	Messages   []map[string]interface{} `json:"messages"`
	System     interface{}              `json:"system,omitempty"`
	Tools      []anthropicTool          `json:"tools,omitempty"`
	Stream     bool                     `json:"stream"`
	Metadata   interface{}              `json:"metadata,omitempty"`
	Thinking   interface{}              `json:"thinking,omitempty"`
	ToolChoice interface{}              `json:"tool_choice,omitempty"`
}

type anthropicTool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	InputSchema map[string]interface{} `json:"input_schema,omitempty"`
	Type        string                 `json:"type,omitempty"`
	DeferLoad   bool                   `json:"defer_loading,omitempty"`
}

type anthropicResponse struct {
	ID         string                   `json:"id"`
	Type       string                   `json:"type"`
	Role       string                   `json:"role"`
	Content    []map[string]interface{} `json:"content"`
	Model      string                   `json:"model"`
	StopReason string                   `json:"stop_reason"`
	Usage      map[string]int           `json:"usage"`
}

// ---------------------------------------------------------------------------
// OpenAI types (what all providers speak)
// ---------------------------------------------------------------------------

type openaiMessage struct {
	Role       string         `json:"role"`
	Content    interface{}    `json:"content,omitempty"`
	ToolCalls  []openaiTC     `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type openaiTC struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openaiTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string                 `json:"name"`
		Description string                 `json:"description"`
		Parameters  map[string]interface{} `json:"parameters"`
	} `json:"function"`
}

type openaiRequest struct {
	Model         string          `json:"model"`
	Messages      []openaiMessage `json:"messages"`
	MaxTokens     int             `json:"max_tokens,omitempty"`
	Tools         []openaiTool    `json:"tools,omitempty"`
	ToolChoice    interface{}     `json:"tool_choice,omitempty"`
	Stream        bool            `json:"stream"`
	StreamOptions interface{}     `json:"stream_options,omitempty"`
}

type openaiResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Role      string     `json:"role"`
			Content   *string    `json:"content"`
			ToolCalls []openaiTC `json:"tool_calls,omitempty"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

type openaiChunk struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Role      string `json:"role,omitempty"`
			Content   string `json:"content,omitempty"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id,omitempty"`
				Type     string `json:"type,omitempty"`
				Function struct {
					Name      string `json:"name,omitempty"`
					Arguments string `json:"arguments,omitempty"`
				} `json:"function"`
			} `json:"tool_calls,omitempty"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage,omitempty"`
}

// ---------------------------------------------------------------------------
// Anthropic → OpenAI request translation
// ---------------------------------------------------------------------------

func buildOpenAIReq(req anthropicRequest, cfg providerConfig, stream bool) openaiRequest {
	msgs := convertMessages(req.Messages)

	if sys := convertSystem(req.System); sys != "" {
		msgs = append([]openaiMessage{{Role: "system", Content: sys}}, msgs...)
	}

	oai := openaiRequest{
		Model:     mapModel(req.Model, cfg),
		Messages:  msgs,
		MaxTokens: req.MaxTokens,
		Stream:    stream,
	}

	if tools := convertTools(req.Tools); len(tools) > 0 {
		oai.Tools = tools
		oai.ToolChoice = "auto"
	}

	if stream {
		oai.StreamOptions = map[string]interface{}{"include_usage": true}
	}

	return oai
}

func mapModel(model string, cfg providerConfig) string {
	l := strings.ToLower(model)
	if strings.Contains(l, "claude") || strings.Contains(l, "opus") ||
		strings.Contains(l, "sonnet") || strings.Contains(l, "haiku") {
		return cfg.model
	}
	return model
}

func convertSystem(sys interface{}) string {
	if sys == nil {
		return ""
	}
	switch v := sys.(type) {
	case string:
		return v
	case []interface{}:
		var parts []string
		for _, block := range v {
			if m, ok := block.(map[string]interface{}); ok && m["type"] == "text" {
				if t, ok := m["text"].(string); ok {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return fmt.Sprintf("%v", sys)
}

func convertMessages(msgs []map[string]interface{}) []openaiMessage {
	var out []openaiMessage
	for _, msg := range msgs {
		role, _ := msg["role"].(string)
		content := msg["content"]

		switch role {
		case "user":
			if s, ok := content.(string); ok {
				out = append(out, openaiMessage{Role: "user", Content: s})
				continue
			}
			if arr, ok := content.([]interface{}); ok {
				var texts []string
				var toolResults []openaiMessage
				for _, block := range arr {
					bm, ok := block.(map[string]interface{})
					if !ok {
						continue
					}
					switch bm["type"] {
					case "text":
						if t, ok := bm["text"].(string); ok && t != "" {
							texts = append(texts, t)
						}
					case "tool_result":
						rc := extractToolResultContent(bm)
						tcID, _ := bm["tool_use_id"].(string)
						toolResults = append(toolResults, openaiMessage{
							Role: "tool", Content: rc, ToolCallID: tcID,
						})
					}
				}
				if len(texts) > 0 {
					out = append(out, openaiMessage{Role: "user", Content: strings.Join(texts, "\n")})
				}
				out = append(out, toolResults...)
			}

		case "assistant":
			if s, ok := content.(string); ok {
				out = append(out, openaiMessage{Role: "assistant", Content: s})
				continue
			}
			if arr, ok := content.([]interface{}); ok {
				var texts []string
				var tcs []openaiTC
				for _, block := range arr {
					bm, ok := block.(map[string]interface{})
					if !ok {
						continue
					}
					switch bm["type"] {
					case "text":
						if t, ok := bm["text"].(string); ok && t != "" {
							texts = append(texts, t)
						}
					case "tool_use":
						inputBytes, _ := json.Marshal(bm["input"])
						id, _ := bm["id"].(string)
						name, _ := bm["name"].(string)
						tc := openaiTC{ID: id, Type: "function"}
						tc.Function.Name = name
						tc.Function.Arguments = string(inputBytes)
						tcs = append(tcs, tc)
					}
				}
				am := openaiMessage{Role: "assistant"}
				if t := strings.Join(texts, "\n"); t != "" {
					am.Content = t
				}
				if len(tcs) > 0 {
					am.ToolCalls = tcs
				}
				out = append(out, am)
			}
		}
	}
	return out
}

func extractToolResultContent(bm map[string]interface{}) string {
	if s, ok := bm["content"].(string); ok {
		return s
	}
	if arr, ok := bm["content"].([]interface{}); ok {
		var parts []string
		for _, rb := range arr {
			if rm, ok := rb.(map[string]interface{}); ok && rm["type"] == "text" {
				if t, ok := rm["text"].(string); ok {
					parts = append(parts, t)
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return "OK"
}

func convertTools(tools []anthropicTool) []openaiTool {
	var out []openaiTool
	for _, t := range tools {
		if t.Type == "server_tool" || t.DeferLoad {
			continue
		}
		ot := openaiTool{Type: "function"}
		ot.Function.Name = t.Name
		ot.Function.Description = t.Description
		if t.InputSchema != nil {
			ot.Function.Parameters = t.InputSchema
		} else {
			ot.Function.Parameters = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
		}
		out = append(out, ot)
	}
	return out
}

// ---------------------------------------------------------------------------
// OpenAI → Anthropic response translation
// ---------------------------------------------------------------------------

func convertResponse(oai openaiResponse, model string) anthropicResponse {
	resp := anthropicResponse{
		ID: oai.ID, Type: "message", Role: "assistant", Model: model,
		Usage: map[string]int{
			"input_tokens":  oai.Usage.PromptTokens,
			"output_tokens": oai.Usage.CompletionTokens,
		},
	}

	if len(oai.Choices) == 0 {
		resp.Content = []map[string]interface{}{{"type": "text", "text": ""}}
		resp.StopReason = "end_turn"
		return resp
	}

	c := oai.Choices[0]
	if c.Message.Content != nil && *c.Message.Content != "" {
		resp.Content = append(resp.Content, map[string]interface{}{"type": "text", "text": *c.Message.Content})
	}

	for _, tc := range c.Message.ToolCalls {
		var input interface{}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &input); err != nil {
			input = map[string]interface{}{"raw": tc.Function.Arguments}
		}
		resp.Content = append(resp.Content, map[string]interface{}{
			"type": "tool_use", "id": tc.ID, "name": tc.Function.Name, "input": input,
		})
	}

	if len(resp.Content) == 0 {
		resp.Content = []map[string]interface{}{{"type": "text", "text": ""}}
	}

	if len(c.Message.ToolCalls) > 0 {
		resp.StopReason = "tool_use"
	} else if c.FinishReason == "length" {
		resp.StopReason = "max_tokens"
	} else {
		resp.StopReason = "end_turn"
	}

	return resp
}
