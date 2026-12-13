package service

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
	"strings"
	"time"

	"sender-service/pkg/model"
)

// deliverTimeout 是单次渠道投递的超时：外部 webhook 卡住不能拖住发送接口。
const deliverTimeout = 8 * time.Second

// deliverWebhook 按渠道类型把消息真正投出去（目前支持 IM webhook：飞书/通用 JSON）。
// 返回 nil 表示 2xx 且业务码为 0。
func deliverWebhook(ctx context.Context, ch model.MessageChannel, content, recipient string) error {
	url := strings.TrimSpace(ch.WebhookUrl)
	if url == "" {
		return fmt.Errorf("渠道 %s 未配置投递地址", ch.Code)
	}
	payload := buildPayload(ch.Type, url, ch.Secret, content, recipient)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("构造投递报文失败：%w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, deliverTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造请求失败：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: deliverTimeout}).Do(req)
	if err != nil {
		return fmt.Errorf("调用投递地址失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("投递地址返回 HTTP %d：%s", resp.StatusCode, clipString(string(raw), 200))
	}
	// 飞书成功是 {"code":0} / {"StatusCode":0}；显式报错时把 code/message 带出来。
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if code, ok := numberField(parsed, "code"); ok && code != 0 {
			return fmt.Errorf("渠道拒绝：code=%v msg=%v", code, parsed["msg"])
		}
		if code, ok := numberField(parsed, "StatusCode"); ok && code != 0 {
			return fmt.Errorf("渠道拒绝：StatusCode=%v msg=%v", code, parsed["StatusMessage"])
		}
	}
	return nil
}

// buildPayload 生成不同渠道的报文：飞书自定义机器人用 msg_type=text（域名是飞书也会自动识别），
// 其它 webhook 用通用 JSON。
func buildPayload(typ, url, secret, content, recipient string) map[string]any {
	if typ == model.ChannelTypeFeishu ||
		strings.Contains(url, "feishu.cn") || strings.Contains(url, "larksuite.com") {
		payload := map[string]any{
			"msg_type": "text",
			"content":  map[string]any{"text": content},
		}
		if secret != "" {
			ts := fmt.Sprint(time.Now().Unix())
			payload["timestamp"] = ts
			payload["sign"] = feishuSign(ts, secret)
		}
		return payload
	}
	return map[string]any{
		"type":      typ,
		"recipient": recipient,
		"text":      content,
		"content":   content,
	}
}

// feishuSign 实现飞书自定义机器人签名：以 "timestamp\nsecret" 为密钥对空串做 HMAC-SHA256 再 base64。
func feishuSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	mac.Write(nil)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func numberField(m map[string]any, key string) (float64, bool) {
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	f, ok := v.(float64)
	return f, ok
}

func clipString(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
