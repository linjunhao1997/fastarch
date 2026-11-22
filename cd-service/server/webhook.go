package server

import (
	"crypto/sha256"
	"encoding/hex"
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

func (s *Server) handleWebhookEvents(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := parseInt(v); err == nil {
			limit = n
		}
	}
	out, err := s.mgr.WebhookEvents(limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("pipeline"))
	if code == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "流水线 code 不能为空")
		return
	}
	p, err := s.mgr.PipelineByCode(code)
	if err != nil {
		if errors.Is(err, release.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "not_found", "流水线不存在")
			return
		}
		log.Printf("ERROR webhook load pipeline %s: %v", code, err)
		writeErr(w, http.StatusInternalServerError, "internal_error", "读取流水线失败")
		return
	}
	provider := gitwebhook.Detect(r)
	if provider == "" {
		writeErr(w, http.StatusBadRequest, "unsupported_provider", "无法识别 Git 平台")
		return
	}
	body, err := readLimitedBody(w, r, 1<<20)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Webhook 请求体超过 1MB")
			return
		}
		writeErr(w, http.StatusBadRequest, "bad_request", "读取请求体失败")
		return
	}
	hash := sha256Hex(body)

	ev, err := gitwebhook.Parse(provider, p.WebhookSecret, r.Header, body)
	if err != nil {
		status := http.StatusUnauthorized
		code := "bad_signature"
		msg := "签名校验失败"
		switch {
		case errors.Is(err, gitwebhook.ErrNotConfigured):
			status, code, msg = http.StatusNotFound, "webhook_not_configured", "该流水线未配置 Webhook 密钥"
		case errors.Is(err, gitwebhook.ErrUnsupportedProvider):
			status, code, msg = http.StatusBadRequest, "unsupported_provider", "无法识别 Git 平台"
		case errors.Is(err, gitwebhook.ErrBadPayload):
			status, code, msg = http.StatusBadRequest, "bad_payload", "Webhook 负载不合法"
		}
		eventID := s.recordWebhookEvent(p, provider, providerEventName(provider, r), nil, hash, "rejected", msg, 0)
		log.Printf("WARN webhook rejected pipeline=%s provider=%s reason=%v", p.Code, provider, err)
		writeJSON(w, status, map[string]any{"code": code, "error": msg, "event_id": eventID})
		return
	}

	if ev.Kind == "ping" {
		eventID := s.recordWebhookEvent(p, provider, "ping", ev, hash, "ignored", "ping", 0)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
		_ = eventID
		return
	}

	if !gitwebhook.RepoMatches(p.RepoURL, ev.Repo) {
		reason := "repo_mismatch"
		if strings.TrimSpace(p.RepoURL) == "" {
			reason = "repo_not_configured"
		}
		eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", reason, 0)
		writeIgnored(w, reason, ev.Version, eventID)
		return
	}
	if ev.Tag == "" && !gitwebhook.MatchBranch(p.BranchFilter, ev.Branch) {
		eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", "branch_mismatch", 0)
		writeIgnored(w, "branch_mismatch", ev.Version, eventID)
		return
	}
	if ev.Version == "" || !gitwebhook.ValidVersion(ev.Version) {
		eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", "version_unavailable", 0)
		writeIgnored(w, "version_unavailable", ev.Version, eventID)
		return
	}
	if p.VersionStrategy == "tag" && ev.Tag == "" {
		eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "ignored", "tag_required", 0)
		writeIgnored(w, "tag_required", ev.Version, eventID)
		return
	}

	env := strings.TrimSpace(p.WebhookEnvironment)
	if env == "" {
		env = "dev"
	}
	operator := "webhook:" + string(provider)
	run, err := s.mgr.CreateRun(p.Code, env, ev.Version, operator)
	if err != nil {
		if errors.Is(err, release.ErrEnvBusy) || errors.Is(err, release.ErrStateConflict) {
			eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "conflict", "环境有发布会话进行中", 0)
			writeJSON(w, http.StatusConflict, map[string]any{"code": "conflict", "error": "环境有发布会话进行中", "event_id": eventID})
			return
		}
		eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "error", err.Error(), 0)
		log.Printf("ERROR webhook trigger pipeline=%s version=%s: %v", p.Code, ev.Version, err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "internal_error", "error": err.Error(), "event_id": eventID})
		return
	}

	eventID := s.recordWebhookEvent(p, provider, ev.Kind, ev, hash, "accepted", "accepted", run.ID)
	log.Printf("INFO webhook accepted pipeline=%s provider=%s version=%s run=%d", p.Code, provider, ev.Version, run.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": "accepted", "run_id": run.ID, "version": ev.Version, "event_id": eventID,
	})
}

func (s *Server) recordWebhookEvent(p *model.Pipeline, provider gitwebhook.Provider, event string, ev *gitwebhook.Event, hash, status, msg string, runID int64) int64 {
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
	if err := s.mgr.RecordWebhookEvent(rec); err != nil {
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
	if provider == gitwebhook.ProviderGitHub {
		if e := strings.ToLower(r.Header.Get("X-GitHub-Event")); e != "" {
			return e
		}
		return "push"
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

func parseInt(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("bad int")
		}
		n = n*10 + int(c-'0')
		if n > 1000 {
			break
		}
	}
	return n, nil
}
