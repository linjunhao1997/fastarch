package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"cd-service/conf"
	"cd-service/pkg/auth"
	"cd-service/pkg/model"
	"cd-service/pkg/release"
	"cd-service/pkg/runner"
)

const (
	srvTestAppID  = int64(1795311703273831832)
	srvTestSecret = "test-secret"
	hookSecret    = "hook-secret"
)

type fakeRunner struct{}

func (fakeRunner) Build(context.Context, runner.BuildSpec) (string, error) { return "build ok", nil }
func (fakeRunner) Deploy(context.Context, runner.DeploySpec) (string, error) {
	return "deploy ok", nil
}
func (fakeRunner) Verify(context.Context, runner.VerifySpec) error { return nil }
func (fakeRunner) StopContainer(context.Context, string) error     { return nil }

type testEnv struct {
	srv *Server
	db  *gorm.DB
}

func newTestServer(t *testing.T, basicFallback bool) *testEnv {
	t.Helper()
	dsn := fmt.Sprintf("file:srvtest_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Pipeline{}, &model.Environment{}, &model.Run{}, &model.Release{}, &model.Approval{}, &model.WebhookEvent{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := time.Now()
	db.Create(&model.Pipeline{ID: 1, Code: "demo-web", Name: "Demo", Image: "cicd/demo-web",
		BuildContext: "cd-service/examples/demo-web", ContainerPort: 80, HealthPath: "/healthz", Enabled: true,
		RepoURL: "github.com/linjunhao1997/fastarch", BranchFilter: "main", WebhookSecret: hookSecret,
		VersionStrategy: "commit", WebhookEnvironment: "dev", CreateTime: now, UpdateTime: now})
	db.Create(&model.Environment{ID: 1, Code: "dev", Name: "开发环境", Runtime: "wslc",
		URL: "http://127.0.0.1:8088", Port: 8088, Status: "ready", CreateTime: now, UpdateTime: now})
	db.Create(&model.Environment{ID: 2, Code: "prod", Name: "生产环境", Runtime: "wslc",
		URL: "http://127.0.0.1:8089", Port: 8089, RequiresApproval: true, Status: "ready", CreateTime: now, UpdateTime: now})

	cfg := &conf.Config{
		Server: conf.ServerConfig{Username: "admin", Password: "cicd-admin"},
		IAM: conf.IAMConfig{
			Enabled: true, BaseURL: "http://127.0.0.1:18080", AppCode: "cicd", AppID: srvTestAppID,
			JWTSecret: srvTestSecret, ApproverUsernames: []string{"cicd_admin"},
			BasicFallback: basicFallback, SessionCookie: "cicd_session", CSRFCookie: "cicd_csrf",
			SSOCookie: "authorization",
		},
	}
	mgr := release.NewManager(db, fakeRunner{}, cfg)
	srv, err := New(cfg, mgr)
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	return &testEnv{srv: srv, db: db}
}

func (e *testEnv) token(t *testing.T, username string, admin bool) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
		UserID: "u-" + username, Username: username, IsAdmin: admin,
		AdmittedAppIDs: []int64{srvTestAppID},
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(30 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	})
	s, err := tok.SignedString([]byte(srvTestSecret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func do(t *testing.T, h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestUnauthenticatedRedirectAndAPI401(t *testing.T) {
	e := newTestServer(t, true)
	h := e.srv.Handler()

	rec := do(t, h, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/login?next=") {
		t.Fatalf("page status=%d location=%s", rec.Code, rec.Header().Get("Location"))
	}

	rec = do(t, h, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "unauthorized") {
		t.Fatalf("api status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestLoginPageRenders(t *testing.T) {
	e := newTestServer(t, true)
	rec := do(t, e.srv.Handler(), httptest.NewRequest(http.MethodGet, "/login?next=%2F", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "登录 CICD") {
		t.Fatalf("status=%d body=%.200s", rec.Code, rec.Body.String())
	}
}

func TestSSOCookieBootstrapsSession(t *testing.T) {
	e := newTestServer(t, false)
	h := e.srv.Handler()
	token := e.token(t, "cicd_admin", false)

	req := httptest.NewRequest(http.MethodGet, "/?sso=1", nil)
	req.AddCookie(&http.Cookie{Name: "authorization", Value: token})
	rec := do(t, h, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("sso entry status=%d location=%s body=%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	var session, csrf string
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "cicd_session":
			session = c.Value
		case "cicd_csrf":
			csrf = c.Value
		}
	}
	if session == "" || csrf == "" {
		t.Fatalf("sso cookies session=%q csrf=%q", session, csrf)
	}

	me := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	me.AddCookie(&http.Cookie{Name: "cicd_session", Value: session})
	recMe := do(t, h, me)
	if recMe.Code != http.StatusOK || !strings.Contains(recMe.Body.String(), "cicd_admin") {
		t.Fatalf("sso me status=%d body=%s", recMe.Code, recMe.Body.String())
	}

	// 没有 ?sso=1 时，IAM authorization Cookie 不能直接进入；CICD 退出后不会又被自动登录。
	plain := httptest.NewRequest(http.MethodGet, "/", nil)
	plain.AddCookie(&http.Cookie{Name: "authorization", Value: token})
	recPlain := do(t, h, plain)
	if recPlain.Code != http.StatusFound || !strings.HasPrefix(recPlain.Header().Get("Location"), "/login?next=") {
		t.Fatalf("plain entry status=%d location=%s", recPlain.Code, recPlain.Header().Get("Location"))
	}

	login := httptest.NewRequest(http.MethodGet, "/login", nil)
	login.AddCookie(&http.Cookie{Name: "authorization", Value: token})
	recLogin := do(t, h, login)
	if recLogin.Code != http.StatusOK || !strings.Contains(recLogin.Body.String(), "登录 CICD") {
		t.Fatalf("login after logout status=%d body=%.200s", recLogin.Code, recLogin.Body.String())
	}
}

func TestCookieAuthMeAndCSRF(t *testing.T) {
	e := newTestServer(t, true)
	h := e.srv.Handler()
	token := e.token(t, "cicd_admin", false)

	rec := httptest.NewRecorder()
	e.srv.auth.Issue(rec, token)
	var csrf string
	session := ""
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "cicd_session":
			session = c.Value
		case "cicd_csrf":
			csrf = c.Value
		}
	}
	if session == "" || csrf == "" {
		t.Fatal("missing cookies")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.AddCookie(&http.Cookie{Name: "cicd_session", Value: session})
	rec2 := do(t, h, req)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "cicd_admin") {
		t.Fatalf("me status=%d body=%s", rec2.Code, rec2.Body.String())
	}

	body := `{"pipeline":"demo-web","environment":"dev","version":"0.1.0"}`
	post := func(withCSRF bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/runs", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: "cicd_session", Value: session})
		req.AddCookie(&http.Cookie{Name: "cicd_csrf", Value: csrf})
		if withCSRF {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		return do(t, h, req)
	}
	if rec := post(false); rec.Code != http.StatusForbidden {
		t.Fatalf("without csrf status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec3 := post(true)
	if rec3.Code != http.StatusAccepted {
		t.Fatalf("with csrf status=%d body=%s", rec3.Code, rec3.Body.String())
	}
	var run model.Run
	e.db.Last(&run)
	if run.Operator != "cicd_admin" {
		t.Fatalf("operator = %q", run.Operator)
	}
}

func TestApprovalPermission(t *testing.T) {
	e := newTestServer(t, true)
	h := e.srv.Handler()
	now := time.Now()
	run := model.Run{PipelineID: 1, EnvironmentID: 2, Kind: model.KindRelease, Version: "1.0.0",
		Image: "cicd/demo-web:1.0.0", Status: model.RunStatusAwaitingApproval, Stage: model.StageApproval,
		Operator: "dev_user", CreateTime: now, UpdateTime: now}
	if err := e.db.Create(&run).Error; err != nil {
		t.Fatalf("create run: %v", err)
	}
	e.db.Create(&model.Approval{RunID: run.ID, Status: "pending", CreateTime: now})

	postApprove := func(tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/runs/%d/approve", run.ID), bytes.NewBufferString(`{"comment":"ok"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		return do(t, h, req)
	}
	if rec := postApprove(e.token(t, "dev_user", false)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-approver status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec := postApprove(e.token(t, "cicd_admin", false))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("approver status=%d body=%s", rec.Code, rec.Body.String())
	}
	var a model.Approval
	e.db.Where("run_id = ?", run.ID).First(&a)
	if a.Approver != "cicd_admin" {
		t.Fatalf("approver = %q", a.Approver)
	}
}

func TestWebhookAcceptedAndRejected(t *testing.T) {
	e := newTestServer(t, true)
	h := e.srv.Handler()

	payload := []byte(`{"ref":"refs/heads/main","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}`)
	mac := hmac.New(sha256.New, []byte(hookSecret))
	mac.Write(payload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/git/demo-web", bytes.NewReader(payload))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", sig)
	rec := do(t, h, req)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"status":"accepted"`) {
		t.Fatalf("webhook status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ev model.WebhookEvent
	e.db.Last(&ev)
	if ev.Status != "accepted" || ev.Version != "sha-abcdef1" || ev.RunID == 0 {
		t.Fatalf("event = %+v", ev)
	}
	var run model.Run
	e.db.First(&run, ev.RunID)
	if run.Operator != "webhook:github" {
		t.Fatalf("operator = %q", run.Operator)
	}

	bad := httptest.NewRequest(http.MethodPost, "/api/webhooks/git/demo-web", bytes.NewReader(payload))
	bad.Header.Set("X-GitHub-Event", "push")
	bad.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	rec = do(t, h, bad)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ev2 model.WebhookEvent
	e.db.Last(&ev2)
	if ev2.Status != "rejected" {
		t.Fatalf("audit = %+v", ev2)
	}
}

func TestBasicFallbackMe(t *testing.T) {
	e := newTestServer(t, true)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.SetBasicAuth("admin", "cicd-admin")
	rec := do(t, e.srv.Handler(), req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"auth_mode":"basic"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWebhookRepoAndBranchFilters(t *testing.T) {
	e := newTestServer(t, true)
	h := e.srv.Handler()
	payload := []byte(`{"ref":"refs/heads/dev","after":"abcdef1234567890","repository":{"full_name":"linjunhao1997/fastarch"}}`)
	mac := hmac.New(sha256.New, []byte(hookSecret))
	mac.Write(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/git/demo-web", bytes.NewReader(payload))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := do(t, h, req)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "branch_mismatch") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ev model.WebhookEvent
	e.db.Last(&ev)
	if ev.Status != "ignored" || ev.RunID != 0 {
		t.Fatalf("event = %+v", ev)
	}
}

func TestLoginRedirectPreservesNext(t *testing.T) {
	e := newTestServer(t, true)
	req := httptest.NewRequest(http.MethodGet, "/some-page?x=1", nil)
	rec := do(t, e.srv.Handler(), req)
	loc, err := url.QueryUnescape(rec.Header().Get("Location"))
	if err != nil || !strings.Contains(loc, "next=/some-page") {
		t.Fatalf("location=%q err=%v", loc, err)
	}
}

func TestWebhookEventsAPIList(t *testing.T) {
	e := newTestServer(t, true)
	h := e.srv.Handler()
	for i := 0; i < 3; i++ {
		e.db.Create(&model.WebhookEvent{PipelineID: 1, Provider: "github", Event: "push",
			Status: []string{"accepted", "ignored", "rejected"}[i], Message: "m", CreateTime: time.Now()})
	}
	req := httptest.NewRequest(http.MethodGet, "/api/webhooks?limit=2", nil)
	req.Header.Set("Authorization", "Bearer "+e.token(t, "cicd_admin", false))
	rec := do(t, h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out []model.WebhookEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("len=%d", len(out))
	}
}
