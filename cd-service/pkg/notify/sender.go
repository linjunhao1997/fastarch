package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sender 走消息中心（sender-service）发通知：模板渲染 + 渠道投递 + 发送记录都由 sender 负责，
// 这样「消息中心 → 发送记录」里能看到每一条发布通知。
//
// 鉴权走「应用凭证」：用 AK/SK 调 IAM 换 access token（sender 判权要求登录态），
// token 到期前复用，避免每条通知都换一次。
type Sender struct {
	baseURL   string // sender HTTP 入口，如 http://sender.fastarch-platform.svc.cluster.local:8081
	authURL   string // IAM 凭证登录：http://iam.fastarch-platform.svc.cluster.local:18081/authentication/credential-auth
	accessKey string
	secretKey string
	channel   string // 发送渠道 code（控制台「发送渠道」里配的那条）
	namespace string // 数据命名空间 code
	client    *http.Client
	now       func() time.Time

	mu     sync.Mutex
	token  string
	expiry time.Time
}

// NewSender 构造消息中心通知客户端；accessKey/secretKey 为空表示未配置。
func NewSender(baseURL, authURL, accessKey, secretKey, channel, namespace string) *Sender {
	if strings.TrimSpace(namespace) == "" {
		namespace = "default"
	}
	return &Sender{
		baseURL:   strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		authURL:   strings.TrimSpace(authURL),
		accessKey: strings.TrimSpace(accessKey),
		secretKey: strings.TrimSpace(secretKey),
		channel:   strings.TrimSpace(channel),
		namespace: namespace,
		client:    &http.Client{Timeout: 10 * time.Second},
		now:       time.Now,
	}
}

// Enabled 表示配了 sender 地址与凭证。
func (s *Sender) Enabled() bool {
	return s != nil && s.baseURL != "" && s.authURL != "" && s.accessKey != "" && s.secretKey != ""
}

// Notify 让 sender 按模板渲染并投递，发送记录同时落在消息中心。
// 返回值带消息中心记录 id，用于把投递结果记到运行记录上（控制台「通知投递」）。
func (s *Sender) Notify(ctx context.Context, m Message) (res Result, err error) {
	if !s.Enabled() {
		return Result{Status: "skipped"}, nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("通知发送异常：%v", r)
			res = Result{Status: "failed", Channel: s.channel, Error: err.Error()}
		}
	}()
	token, err := s.tokenOf(ctx)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, Error: err.Error()}, err
	}
	body := map[string]any{
		"recipient":    m.Recipient,
		"templateCode": m.Template,
		"channel":      s.channel,
		"variables":    m.Variables,
		"content":      strings.Join(m.Lines, "\n"),
		"dedupeKey":    m.DedupeKey,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, Error: err.Error()}, fmt.Errorf("构造通知报文失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/sender/messages", bytes.NewReader(raw))
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, Error: err.Error()}, fmt.Errorf("构造通知请求失败：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Fa-Namespace-Code", s.namespace)
	resp, err := s.client.Do(req)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, Error: err.Error()}, fmt.Errorf("调用消息中心失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("消息中心返回 HTTP %d：%s", resp.StatusCode, truncate(string(payload), 200))
		return Result{Status: "failed", Channel: s.channel, Error: msg}, errors.New(msg)
	}
	var record struct {
		ID         string `json:"id"`
		SendStatus string `json:"sendStatus"`
		FailReason string `json:"failReason"`
		LastError  string `json:"lastError"`
		RetryCount int32  `json:"retryCount"`
	}
	out := Result{Status: "sent", Channel: s.channel}
	if err := json.Unmarshal(payload, &record); err == nil {
		if id, perr := strconv.ParseInt(strings.TrimSpace(record.ID), 10, 64); perr == nil {
			out.RecordID = id
		}
		out.RetryCount = int(record.RetryCount)
		if record.SendStatus == "failed" {
			reason := record.FailReason
			if reason == "" {
				reason = record.LastError
			}
			return Result{Status: "failed", Channel: s.channel, RecordID: out.RecordID,
				RetryCount: out.RetryCount, Error: "渠道投递失败：" + reason}, fmt.Errorf("渠道投递失败：%s", reason)
		}
	}
	return out, nil
}

// Resend 让消息中心按发送记录 id 重投一次（记录已是 failed 终态时用）。
// 返回重投后的记录状态，便于把最新的重试次数写回运行记录。
func (s *Sender) Resend(ctx context.Context, recordID int64) (Result, error) {
	if !s.Enabled() {
		return Result{Status: "skipped"}, nil
	}
	if recordID <= 0 {
		return Result{Status: "skipped", Channel: s.channel}, fmt.Errorf("没有可重发的发送记录")
	}
	token, err := s.tokenOf(ctx)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, RecordID: recordID, Error: err.Error()}, err
	}
	url := fmt.Sprintf("%s/sender/records/%d/resend", s.baseURL, recordID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, RecordID: recordID, Error: err.Error()}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Fa-Namespace-Code", s.namespace)
	resp, err := s.client.Do(req)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, RecordID: recordID, Error: err.Error()}, fmt.Errorf("调用消息中心失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("消息中心返回 HTTP %d：%s", resp.StatusCode, truncate(string(payload), 200))
		return Result{Status: "failed", Channel: s.channel, RecordID: recordID, Error: msg}, errors.New(msg)
	}
	out := Result{Status: "pending", Channel: s.channel, RecordID: recordID}
	var record struct {
		SendStatus string `json:"sendStatus"`
		FailReason string `json:"failReason"`
		RetryCount int32  `json:"retryCount"`
	}
	if err := json.Unmarshal(payload, &record); err == nil {
		out.RetryCount = int(record.RetryCount)
		if record.SendStatus != "" {
			out.Status = record.SendStatus
		}
	}
	return out, nil
}

// Record 查询一条发送记录的当前状态（重发是异步的，需要回头确认最终结果）。
func (s *Sender) Record(ctx context.Context, recordID int64) (Result, error) {
	if !s.Enabled() || recordID <= 0 {
		return Result{Status: "skipped", Channel: s.channel}, nil
	}
	token, err := s.tokenOf(ctx)
	if err != nil {
		return Result{Status: "failed", Channel: s.channel, RecordID: recordID, Error: err.Error()}, err
	}
	url := fmt.Sprintf("%s/sender/records/%d", s.baseURL, recordID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Fa-Namespace-Code", s.namespace)
	resp, err := s.client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("调用消息中心失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("消息中心返回 HTTP %d：%s", resp.StatusCode, truncate(string(payload), 200))
	}
	var record struct {
		SendStatus string `json:"sendStatus"`
		FailReason string `json:"failReason"`
		LastError  string `json:"lastError"`
		RetryCount int32  `json:"retryCount"`
	}
	if err := json.Unmarshal(payload, &record); err != nil {
		return Result{}, fmt.Errorf("解析发送记录失败：%w", err)
	}
	out := Result{
		Status:     record.SendStatus,
		Channel:    s.channel,
		RecordID:   recordID,
		RetryCount: int(record.RetryCount),
	}
	if record.SendStatus == "failed" {
		out.Error = record.FailReason
		if out.Error == "" {
			out.Error = record.LastError
		}
	}
	return out, nil
}

// tokenOf 返回可用的 access token，必要时用 AK/SK 换一枚。
func (s *Sender) tokenOf(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && s.now().Before(s.expiry) {
		return s.token, nil
	}
	raw, _ := json.Marshal(map[string]string{
		"accessKey": s.accessKey,
		"secretKey": s.secretKey,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.authURL, bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("构造凭证登录请求失败：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("凭证登录失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("凭证登录返回 HTTP %d：%s", resp.StatusCode, truncate(string(payload), 200))
	}
	var out struct {
		AccessToken string `json:"accessToken"`
		// protojson 会把 int64 编码成字符串，这里两种都要吃。
		ExpiresIn json.RawMessage `json:"expiresIn"`
	}
	if err := json.Unmarshal(payload, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("凭证登录响应异常：%s", truncate(string(payload), 200))
	}
	ttl := parseSeconds(out.ExpiresIn)
	if ttl <= 0 {
		ttl = time.Minute
	}
	s.token = out.AccessToken
	// 留 1 分钟余量，避免临界到期。
	s.expiry = s.now().Add(ttl - time.Minute)
	if s.expiry.Before(s.now()) {
		s.expiry = s.now().Add(ttl / 2)
	}
	return s.token, nil
}

// parseSeconds 兼容 protojson 的两种写法："7200" 与 7200；解析不出按 60 秒兜底。
func parseSeconds(raw json.RawMessage) time.Duration {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return time.Minute
}
