// Package notify 是发布结果的外部通知出口。
//
// 目前只有飞书群自定义机器人：一条 webhook + 可选的「签名校验」secret，
// 不需要应用凭证。通知失败只记日志，绝不能反过来影响发布结果。
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Feishu 是飞书群自定义机器人的客户端。
type Feishu struct {
	webhook string
	secret  string
	client  *http.Client
	now     func() time.Time
}

// NewFeishu 构造客户端；secret 为空表示机器人没开签名校验。
func NewFeishu(webhook, secret string) *Feishu {
	return &Feishu{
		webhook: strings.TrimSpace(webhook),
		secret:  strings.TrimSpace(secret),
		client:  &http.Client{Timeout: 8 * time.Second},
		now:     time.Now,
	}
}

// Enabled 表示配了 webhook。
func (f *Feishu) Enabled() bool { return f != nil && f.webhook != "" }

// Notify 发一条卡片消息；level 为 error 时用红色标题栏。
func (f *Feishu) Notify(ctx context.Context, m Message) (Result, error) {
	fail := func(err error) (Result, error) {
		return Result{Status: "failed", Channel: "feishu", Error: err.Error()}, err
	}
	if !f.Enabled() {
		return Result{Status: "skipped"}, nil
	}
	title, level, lines := m.Title, m.Level, m.Lines
	body := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"config": map[string]any{"wide_screen_mode": true},
			"header": map[string]any{
				"template": cardTemplate(level),
				"title":    map[string]any{"tag": "plain_text", "content": title},
			},
			"elements": []any{
				map[string]any{
					"tag":  "div",
					"text": map[string]any{"tag": "lark_md", "content": strings.Join(lines, "\n")},
				},
			},
		},
	}
	// 签名校验：body 里带 timestamp 与 sign，两者一起算，缺一个飞书就拒收。
	if f.secret != "" {
		ts := strconv.FormatInt(f.now().Unix(), 10)
		body["timestamp"] = ts
		body["sign"] = Sign(ts, f.secret)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fail(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.webhook, bytes.NewReader(raw))
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("飞书返回 HTTP %d：%s", resp.StatusCode, truncate(string(payload), 200)))
	}
	// 成功是 {"code":0,"msg":"success"}；老版本返回 {"StatusCode":0}。
	var out struct {
		Code       *int   `json:"code"`
		Msg        string `json:"msg"`
		StatusCode *int   `json:"StatusCode"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return fail(fmt.Errorf("飞书响应不是 JSON：%s", truncate(string(payload), 200)))
	}
	if out.Code != nil && *out.Code != 0 {
		return fail(fmt.Errorf("飞书拒绝接收：code=%d msg=%s", *out.Code, out.Msg))
	}
	if out.Code == nil && out.StatusCode != nil && *out.StatusCode != 0 {
		return fail(fmt.Errorf("飞书拒绝接收：StatusCode=%d msg=%s", *out.StatusCode, out.Msg))
	}
	return Result{Status: "sent", Channel: "feishu"}, nil
}

// Sign 是飞书自定义机器人的签名算法：以 "timestamp\nsecret" 为密钥，
// 对空串做 HMAC-SHA256，再 base64。
func Sign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func cardTemplate(level string) string {
	switch level {
	case "error", "failed":
		return "red"
	case "warning", "degraded":
		return "orange"
	case "success", "ready":
		return "green"
	default:
		return "blue"
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
