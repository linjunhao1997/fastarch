package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"html"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"cd-service/conf"
	"cd-service/pkg/auth"
	"cd-service/pkg/iam"
	"cd-service/pkg/release"
	"cd-service/web"
)

type ctxKey string

const (
	ctxUser     ctxKey = "user"
	ctxIdentity ctxKey = "identity"
)

type Server struct {
	cfg       *conf.Config
	mgr       *release.Manager
	html      []byte
	loginHTML []byte
	auth      *auth.Service
	iam       *iam.Client
}

func New(cfg *conf.Config, mgr *release.Manager) (*Server, error) {
	index, err := web.Index()
	if err != nil {
		return nil, err
	}
	login, err := web.Login()
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg: cfg, mgr: mgr, html: index, loginHTML: login,
		auth: auth.New(cfg.IAM),
	}
	if cfg.IAM.Enabled {
		s.iam = iam.NewClient(cfg.IAM.BaseURL, cfg.IAM.AppCode)
	}
	if cfg.IAM.BasicFallback {
		log.Printf("WARN iam.basic_fallback is enabled; Basic Auth should only be used for local break-glass")
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /login", s.handleLoginPage)
	mux.HandleFunc("POST /auth/login", s.handleLogin)
	mux.HandleFunc("POST /auth/logout", s.handleLogout)
	mux.HandleFunc("POST /api/webhooks/git/{pipeline}", s.handleWebhook)
	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.HandleFunc("GET /api/webhooks", s.handleWebhookEvents)
	mux.HandleFunc("GET /api/overview", s.handleOverview)
	mux.HandleFunc("GET /api/pipelines", s.handlePipelines)
	mux.HandleFunc("GET /api/environments", s.handleEnvironments)
	mux.HandleFunc("POST /api/runs", s.handleCreateRun)
	mux.HandleFunc("GET /api/runs", s.handleRuns)
	mux.HandleFunc("GET /api/runs/{id}", s.handleRunDetail)
	mux.HandleFunc("POST /api/runs/{id}/approve", s.handleApprove)
	mux.HandleFunc("POST /api/runs/{id}/reject", s.handleReject)
	mux.HandleFunc("POST /api/environments/{code}/rollback", s.handleRollback)
	mux.HandleFunc("GET /", s.handleIndex)
	return securityHeaders(s.authMiddleware(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/login" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func publicPath(path string) bool {
	return path == "/healthz" || path == "/login" || path == "/auth/login"
}

func webhookPath(path string) bool {
	return strings.HasPrefix(path, "/api/webhooks/git/")
}

func apiPath(path string) bool { return strings.HasPrefix(path, "/api/") }

// ssoEntry 只允许从统一控制台显式进入根页面时做 Cookie 会话交换。
func ssoEntry(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/" && r.URL.Query().Get("sso") == "1"
}

func unsafeMethod(m string) bool {
	return m == http.MethodPost || m == http.MethodPut || m == http.MethodPatch || m == http.MethodDelete
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if publicPath(r.URL.Path) || webhookPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		id, err := s.identity(r)
		if err != nil && ssoEntry(r) {
			token, ssoErr := s.auth.SSOTokenFromRequest(r)
			if ssoErr == nil {
				// 把浏览器已带到 8084 的 IAM Cookie 换成本服务的 HttpOnly 会话，
				// 避免跳独立登录页；交换后回到不带 ?sso=1 的根路径。
				s.auth.Issue(w, token)
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			err = ssoErr
		}
		if err != nil {
			if apiPath(r.URL.Path) {
				status := http.StatusUnauthorized
				code := "unauthorized"
				msg := "需要有效身份"
				if errors.Is(err, auth.ErrNoAdmission) {
					status = http.StatusForbidden
					code = "no_admission"
					msg = "该账号未接入 CICD"
				}
				writeErr(w, status, code, msg)
				return
			}
			nextURL := "/login?next=" + url.QueryEscape(r.URL.RequestURI())
			http.Redirect(w, r, nextURL, http.StatusFound)
			return
		}
		if id.AuthMode == "iam" && unsafeMethod(r.Method) && !s.auth.CSRFOK(r) {
			writeErr(w, http.StatusForbidden, "csrf_failed", "CSRF 校验失败，请刷新页面重试")
			return
		}
		ctx := context.WithValue(r.Context(), ctxIdentity, id)
		ctx = context.WithValue(ctx, ctxUser, id.Username)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// identity 依次尝试 Bearer/Cookie，再尝试 Basic 兜底；返回统一身份。
func (s *Server) identity(r *http.Request) (*auth.Identity, error) {
	if s.cfg.IAM.Enabled {
		id, err := s.auth.IdentityFromRequest(r)
		if err == nil {
			return id, nil
		}
		if _, _, ok := r.BasicAuth(); ok && s.cfg.IAM.BasicFallback {
			if id, ok := s.basicIdentity(r); ok {
				return id, nil
			}
		}
		return nil, err
	}
	if id, ok := s.basicIdentity(r); ok {
		return id, nil
	}
	return nil, auth.ErrUnauthorized
}

func (s *Server) basicIdentity(r *http.Request) (*auth.Identity, bool) {
	user, pass, ok := r.BasicAuth()
	if !ok || subtle.ConstantTimeCompare([]byte(user), []byte(s.cfg.Server.Username)) != 1 ||
		subtle.ConstantTimeCompare([]byte(pass), []byte(s.cfg.Server.Password)) != 1 {
		return nil, false
	}
	return &auth.Identity{
		Username: user, IsAdmin: true, CanRun: true, CanApprove: true, AuthMode: "basic",
	}, true
}

func identityOf(r *http.Request) *auth.Identity {
	id, _ := r.Context().Value(ctxIdentity).(*auth.Identity)
	return id
}

func userOf(r *http.Request) string {
	if id := identityOf(r); id != nil {
		return id.Username
	}
	user, _ := r.Context().Value(ctxUser).(string)
	return user
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(s.html)
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if id, err := s.identity(r); err == nil && id != nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	s.renderLogin(w, http.StatusOK, "", safeNext(r.URL.Query().Get("next")))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, http.StatusBadRequest, "请求格式不正确", "/")
		return
	}
	identifier := strings.TrimSpace(r.FormValue("identifier"))
	password := r.FormValue("password")
	next := safeNext(r.FormValue("next"))
	if identifier == "" || password == "" {
		s.renderLogin(w, http.StatusBadRequest, "请输入账号和密码", next)
		return
	}
	if s.iam == nil {
		s.renderLogin(w, http.StatusBadRequest, "IAM 登录未启用，请使用本机兜底账号", next)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	token, err := s.iam.PasswordAuth(ctx, identifier, password)
	if err != nil {
		if errors.Is(err, iam.ErrInvalidCredentials) {
			s.renderLogin(w, http.StatusUnauthorized, "账号或密码不正确", next)
			return
		}
		log.Printf("WARN iam password-auth failed: %v", err)
		s.renderLogin(w, http.StatusBadGateway, "IAM 暂时不可用，请稍后重试或使用本机兜底", next)
		return
	}
	id, err := s.auth.VerifyToken(token)
	if err != nil {
		if errors.Is(err, auth.ErrNoAdmission) {
			s.renderLogin(w, http.StatusForbidden, "该账号未接入 CICD，请联系管理员", next)
			return
		}
		log.Printf("WARN iam token rejected: %v", err)
		s.renderLogin(w, http.StatusBadGateway, "IAM 返回的凭证无效，请稍后重试", next)
		return
	}
	log.Printf("INFO login username=%s user_id=%s", id.Username, id.UserID)
	s.auth.Issue(w, token)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.Clear(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) renderLogin(w http.ResponseWriter, status int, msg, next string) {
	page := string(s.loginHTML)
	page = strings.ReplaceAll(page, "{{ERROR}}", html.EscapeString(msg))
	page = strings.ReplaceAll(page, "{{NEXT}}", html.EscapeString(next))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(page))
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	return next
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	id := identityOf(r)
	if id == nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "需要有效身份")
		return
	}
	writeJSON(w, http.StatusOK, id)
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	out, err := s.mgr.Overview()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePipelines(w http.ResponseWriter, r *http.Request) {
	out, err := s.mgr.Pipelines()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleEnvironments(w http.ResponseWriter, r *http.Request) {
	out, err := s.mgr.Environments()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	out, err := s.mgr.Runs(limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRunDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "运行 id 不合法")
		return
	}
	out, err := s.mgr.RunDetail(id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type createRunReq struct {
	Pipeline    string `json:"pipeline"`
	Environment string `json:"environment"`
	Version     string `json:"version"`
	TaskID      string `json:"task_id"`
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	if id := identityOf(r); id != nil && !id.CanRun {
		writeErr(w, http.StatusForbidden, "forbidden", "没有发起发布的权限")
		return
	}
	var req createRunReq
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求体不是合法 JSON："+err.Error())
		return
	}
	run, err := s.mgr.CreateRun(req.Pipeline, req.Environment, req.Version, userOf(r), req.TaskID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

type decisionReq struct {
	Comment string `json:"comment"`
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	if id := identityOf(r); id != nil && !id.CanApprove {
		writeErr(w, http.StatusForbidden, "forbidden", "没有生产审批权限")
		return
	}
	runID, ok := pathID(w, r)
	if !ok {
		return
	}
	var req decisionReq
	_ = decodeOptional(r, &req)
	if err := s.mgr.Approve(runID, userOf(r), req.Comment); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"id": runID, "status": "approved"})
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	if id := identityOf(r); id != nil && !id.CanApprove {
		writeErr(w, http.StatusForbidden, "forbidden", "没有生产审批权限")
		return
	}
	runID, ok := pathID(w, r)
	if !ok {
		return
	}
	var req decisionReq
	_ = decodeOptional(r, &req)
	if err := s.mgr.Reject(runID, userOf(r), req.Comment); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": runID, "status": "rejected"})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	if id := identityOf(r); id != nil && !id.CanRun {
		writeErr(w, http.StatusForbidden, "forbidden", "没有发起回滚的权限")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "环境 code 不能为空")
		return
	}
	run, err := s.mgr.Rollback(code, userOf(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, release.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, release.ErrInvalidVersion), errors.Is(err, release.ErrNoPrevious):
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, release.ErrEnvBusy), errors.Is(err, release.ErrStateConflict):
		writeErr(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, release.ErrPipelineOffline):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "internal_error", err.Error())
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "运行 id 不合法")
		return 0, false
	}
	return id, true
}

func decode(r *http.Request, dst any) error {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func decodeOptional(r *http.Request, dst any) error {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "error": msg})
}
