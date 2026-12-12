package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"cd-service/pkg/gitwebhook"
	"cd-service/pkg/model"
	"cd-service/pkg/release"
)

var errBodyTooLarge = errors.New("body too large")

// WebhookHandler 承接 Git Webhook 触发的发布：验签、过滤仓库/分支/版本、
// 记录审计事件并调用发布管理器。挂在管控面网关（8085）上，替代原 8084 的
// /api/webhooks/git/{pipeline}；签名与负载逻辑复用 pkg/gitwebhook。
type WebhookHandler struct {
	mgr *release.Manager
}

// NewWebhookHandler 构造 Webhook 接收器。
func NewWebhookHandler(mgr *release.Manager) *WebhookHandler {
	return &WebhookHandler{mgr: mgr}
}

// ServeHTTP 处理 POST /api/webhooks/git/{pipeline}。
func (h *WebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"code": "method_not_allowed", "error": "仅支持 POST"})
		return
	}
	code := strings.TrimSpace(r.PathValue("pipeline"))
	if code == "" {
		code = strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/webhooks/git/"))
	}
	if code == "" || strings.Contains(code, "/") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_request", "error": "流水线 code 不能为空"})
		return
	}
	p, err := h.mgr.PipelineByCode(code)
	if err != nil {
		if errors.Is(err, release.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]any{"code": "not_found", "error": "流水线不存在"})
			return
		}
		log.Printf("ERROR webhook load pipeline %s: %v", code, err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "internal_error", "error": "读取流水线失败"})
		return
	}
	provider := gitwebhook.Detect(r)
	if provider == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "unsupported_provider", "error": "无法识别 Git 平台"})
		return
	}
	body, err := readLimitedBody(w, r, 1<<20)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"code": "payload_too_large", "error": "Webhook 请求体超过 1MB"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_request", "error": "读取请求体失败"})
		return
	}
	hash := sha256Hex(body)

	ev, err := gitwebhook.Parse(provider, p.WebhookSecret, r.Header, body)
	if err != nil {
		st, c, msg := http.StatusUnauthorized, "bad_signature", "签名校验失败"
		switch {
		case errors.Is(err, gitwebhook.ErrNotConfigured):
			st, c, msg = http.StatusNotFound, "webhook_not_configured", "该流水线未配置 Webhook 密钥"
		case errors.Is(err, gitwebhook.ErrUnsupportedProvider):
			st, c, msg = http.StatusBadRequest, "unsupported_provider", "无法识别 Git 平台"
		case errors.Is(err, gitwebhook.ErrBadPayload):
			st, c, msg = http.StatusBadRequest, "bad_payload", "Webhook 负载不合法"
		}
		eventID := h.recordWebhookEvent(p, provider, providerEventName(provider, r), nil, hash, "rejected", msg, 0)
		log.Printf("WARN webhook rejected pipeline=%s provider=%s reason=%v", p.Code, provider, err)
		writeJSON(w, st, map[string]any{"code": c, "error": msg, "event_id": eventID})
		return
	}

	if ev.Kind == "ping" {
		h.recordWebhookEvent(p, provider, "ping", ev, hash, "ignored", "ping", 0)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
		return
	}

	if !gitwebhook.RepoMatches(p.RepoURL, ev.Repo) {
		reason := "repo_mismatch"
		if strings.TrimSpace(p.RepoURL) == "" {
			reason = "repo_not_configured"
		}
		eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", reason, 0)
		writeIgnored(w, reason, ev.Version, eventID)
		return
	}
	if ev.Tag == "" && !gitwebhook.MatchBranch(p.BranchFilter, ev.Branch) {
		eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", "branch_mismatch", 0)
		writeIgnored(w, "branch_mismatch", ev.Version, eventID)
		return
	}
	if ev.Version == "" || !gitwebhook.ValidVersion(ev.Version) {
		eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", "version_unavailable", 0)
		writeIgnored(w, "version_unavailable", ev.Version, eventID)
		return
	}
	if p.VersionStrategy == "tag" && ev.Tag == "" {
		eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", "tag_required", 0)
		writeIgnored(w, "tag_required", ev.Version, eventID)
		return
	}

	env := strings.TrimSpace(p.WebhookEnvironment)
	if env == "" {
		env = "dev"
	}
	operator := "webhook:" + string(provider)
	ref := ev.Branch
	if ev.Tag != "" {
		ref = ev.Tag
	}
	run, err := h.mgr.CreateRunFrom(p.Code, env, ev.Version, operator, ref, ev.CommitSHA)
	if err != nil {
		if errors.Is(err, release.ErrEnvBusy) || errors.Is(err, release.ErrStateConflict) {
			eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "conflict", "环境有发布会话进行中", 0)
			writeJSON(w, http.StatusConflict, map[string]any{"code": "conflict", "error": "环境有发布会话进行中", "event_id": eventID})
			return
		}
		eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "error", err.Error(), 0)
		log.Printf("ERROR webhook trigger pipeline=%s version=%s: %v", p.Code, ev.Version, err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "internal_error", "error": err.Error(), "event_id": eventID})
		return
	}

	eventID := h.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "accepted", "accepted", run.ID)
	log.Printf("INFO webhook accepted pipeline=%s provider=%s version=%s run=%d", p.Code, provider, ev.Version, run.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": "accepted", "run_id": run.ID, "version": ev.Version, "event_id": eventID,
	})
}

func (h *WebhookHandler) recordWebhookEvent(p *model.Pipeline, provider gitwebhook.Provider, event string, ev *gitwebhook.Event, hash, status, msg string, runID int64) int64 {
	rec := &model.WebhookEvent{
		PipelineID: p.ID, Provider: string(provider), Event: event,
		Status: status, Message: msg, RunID: runID, PayloadHash: hash,
	}
	if ev != nil {
		rec.Repo = ev.Repo
		rec.Ref = ev.Ref
		rec.Branch = ev.Branch
		rec.Tag = ev.Tag
		rec.CommitSHA = ev.CommitSHA
		rec.Version = ev.Version
	}
	if err := h.mgr.RecordWebhookEvent(rec); err != nil {
		log.Printf("ERROR webhook audit failed pipeline=%s event=%s: %v", p.Code, event, err)
		return 0
	}
	return rec.ID
}

func writeIgnored(w http.ResponseWriter, reason, version string, eventID int64) {
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": "ignored", "reason": reason, "version": version, "event_id": eventID,
	})
}

func providerEventName(provider gitwebhook.Provider, r *http.Request) string {
	switch provider {
	case gitwebhook.ProviderGitHub:
		if e := strings.ToLower(r.Header.Get("X-GitHub-Event")); e != "" {
			return e
		}
	case gitwebhook.ProviderGitea:
		if e := strings.ToLower(r.Header.Get("X-Gitea-Event")); e != "" {
			return e
		}
	}
	return "push"
}

func readLimitedBody(w http.ResponseWriter, r *http.Request, max int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, max)
	defer r.Body.Close()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, errBodyTooLarge
		}
		return nil, err
	}
	return body, nil
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
