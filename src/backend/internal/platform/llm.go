package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

var llmClient = &http.Client{
	Timeout:       75 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Complete never includes provider response bodies, tokens or user messages in
// errors. The public text and structured calls are the only fields we retain.
func (s *Store) Complete(ctx context.Context, endpoint, key, model string, messages []Message, tools []map[string]any, jsonMode bool) (Message, error) {
	started := time.Now()
	defer func() { s.lastLLM.Store(time.Since(started).Nanoseconds()) }()
	var zero Message
	base, err := url.Parse(endpoint)
	if err != nil || base.Host == "" || base.User != nil || key == "" || model == "" {
		return zero, errors.New("模型配置不完整")
	}
	base.Path = strings.TrimRight(base.Path, "/")
	if !strings.HasSuffix(base.Path, "/chat/completions") {
		base.Path += "/chat/completions"
	}
	data := map[string]any{"model": model, "messages": messages, "stream": false}
	if len(tools) > 0 {
		data["tools"] = tools
	}
	if jsonMode {
		data["response_format"] = map[string]string{"type": "json_object"}
	}
	// DeepSeek's thinking mode requires replaying private reasoning in tool turns.
	// Keep it disabled so that context_json only stores visible messages.
	if strings.EqualFold(base.Hostname(), "api.deepseek.com") {
		data["thinking"] = map[string]string{"type": "disabled"}
	}
	buf, err := json.Marshal(data)
	if err != nil {
		return zero, errors.New("模型请求格式错误")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base.String(), bytes.NewReader(buf))
	if err != nil {
		return zero, errors.New("模型地址无效")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := llmClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, errors.New("模型连接失败或超时")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("模型服务返回 HTTP %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
			Finish  string  `json:"finish_reason"`
		} `json:"choices"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return zero, errors.New("模型响应格式无效")
	}
	choice := out.Choices[0]
	if choice.Finish != "" && choice.Finish != "stop" && choice.Finish != "tool_calls" {
		return zero, errors.New("模型响应不完整")
	}
	msg := choice.Message
	if msg.Role != "assistant" || (len(msg.ToolCalls) == 0 && strings.TrimSpace(msg.Content) == "") || len(msg.ToolCalls) > 16 {
		return zero, errors.New("模型没有返回有效答复")
	}
	seen := map[string]bool{}
	for _, call := range msg.ToolCalls {
		if len(tools) == 0 || call.Type != "function" || call.ID == "" || len(call.ID) > 256 || seen[call.ID] || call.Function.Name == "" || len(call.Function.Arguments) > 65536 {
			return zero, errors.New("模型工具调用格式无效")
		}
		seen[call.ID] = true
	}
	return msg, nil
}
