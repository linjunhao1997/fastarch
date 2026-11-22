package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"cd-service/conf"
)

const testAppID int64 = 1795311703273831832

func makeToken(t *testing.T, secret string, claims Claims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func baseClaims() Claims {
	return Claims{
		UserID:         "u1",
		Username:       "cicd_admin",
		IsAdmin:        false,
		AdmittedAppIDs: []int64{testAppID},
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(30 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	}
}

func newSvc() *Service {
	return New(conf.IAMConfig{
		Enabled:           true,
		AppID:             testAppID,
		JWTSecret:         "test-secret",
		ApproverUsernames: []string{"cicd_admin", "Release.Boss"},
		SSOCookie:         "authorization",
	})
}

func TestVerifyTokenValidAdmitted(t *testing.T) {
	svc := newSvc()
	id, err := svc.VerifyToken(makeToken(t, "test-secret", baseClaims()))
	if err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if id.Username != "cicd_admin" || id.UserID != "u1" {
		t.Fatalf("identity = %+v", id)
	}
	if !id.CanRun || !id.CanApprove || id.IsAdmin {
		t.Fatalf("permissions = %+v", id)
	}
}

func TestVerifyTokenAdminBypassesAdmission(t *testing.T) {
	c := baseClaims()
	c.IsAdmin = true
	c.AdmittedAppIDs = nil
	id, err := newSvc().VerifyToken(makeToken(t, "test-secret", c))
	if err != nil {
		t.Fatalf("admin should pass: %v", err)
	}
	if !id.IsAdmin || !id.CanApprove || !id.CanRun {
		t.Fatalf("admin identity = %+v", id)
	}
}

func TestVerifyTokenNoAdmission(t *testing.T) {
	c := baseClaims()
	c.AdmittedAppIDs = []int64{1}
	_, err := newSvc().VerifyToken(makeToken(t, "test-secret", c))
	if !errors.Is(err, ErrNoAdmission) {
		t.Fatalf("err = %v, want ErrNoAdmission", err)
	}
}

func TestVerifyTokenExpired(t *testing.T) {
	c := baseClaims()
	c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-2 * time.Minute))
	_, err := newSvc().VerifyToken(makeToken(t, "test-secret", c))
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestVerifyTokenWrongSignature(t *testing.T) {
	_, err := newSvc().VerifyToken(makeToken(t, "other-secret", baseClaims()))
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestVerifyTokenMissingExp(t *testing.T) {
	c := baseClaims()
	c.ExpiresAt = nil
	_, err := newSvc().VerifyToken(makeToken(t, "test-secret", c))
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestVerifyTokenEmptySecretFails(t *testing.T) {
	svc := New(conf.IAMConfig{Enabled: true, AppID: testAppID})
	if _, err := svc.VerifyToken("anything"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v", err)
	}
}

func TestIdentityFromRequestBearerThenCookie(t *testing.T) {
	svc := newSvc()
	token := makeToken(t, "test-secret", baseClaims())

	r := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	id, err := svc.IdentityFromRequest(r)
	if err != nil || id.AuthMode != "bearer" {
		t.Fatalf("bearer identity = %+v err=%v", id, err)
	}

	r2 := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	r2.AddCookie(&http.Cookie{Name: svc.SessionCookie(), Value: token})
	id2, err := svc.IdentityFromRequest(r2)
	if err != nil || id2.AuthMode != "iam" {
		t.Fatalf("cookie identity = %+v err=%v", id2, err)
	}
}

func TestSSOTokenFromRequest(t *testing.T) {
	svc := newSvc()
	token := makeToken(t, "test-secret", baseClaims())

	r := httptest.NewRequest(http.MethodGet, "/?sso=1", nil)
	r.AddCookie(&http.Cookie{Name: "authorization", Value: token})
	got, err := svc.SSOTokenFromRequest(r)
	if err != nil || got != token {
		t.Fatalf("sso token = %q err=%v", got, err)
	}

	r2 := httptest.NewRequest(http.MethodGet, "/?sso=1", nil)
	if _, err := svc.SSOTokenFromRequest(r2); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("missing cookie err = %v", err)
	}

	disabled := New(conf.IAMConfig{Enabled: true, AppID: testAppID, JWTSecret: "test-secret"})
	r3 := httptest.NewRequest(http.MethodGet, "/?sso=1", nil)
	r3.AddCookie(&http.Cookie{Name: "authorization", Value: token})
	if _, err := disabled.SSOTokenFromRequest(r3); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("disabled sso err = %v", err)
	}
}

func TestIssueAndCSRF(t *testing.T) {
	svc := newSvc()
	rec := httptest.NewRecorder()
	svc.Issue(rec, "signed-token")

	cookies := rec.Result().Cookies()
	var session, csrf *http.Cookie
	for _, c := range cookies {
		switch c.Name {
		case svc.SessionCookie():
			session = c
		case svc.CSRFCookie():
			csrf = c
		}
	}
	if session == nil || csrf == nil {
		t.Fatalf("cookies = %+v", cookies)
	}
	if !session.HttpOnly || csrf.HttpOnly {
		t.Fatalf("HttpOnly session=%v csrf=%v", session.HttpOnly, csrf.HttpOnly)
	}

	r := httptest.NewRequest(http.MethodPost, "/api/runs", nil)
	r.AddCookie(csrf)
	r.Header.Set("X-CSRF-Token", csrf.Value)
	if !svc.CSRFOK(r) {
		t.Fatal("matching csrf should pass")
	}
	r.Header.Set("X-CSRF-Token", "wrong")
	if svc.CSRFOK(r) {
		t.Fatal("wrong csrf should fail")
	}
	r.Header.Del("X-CSRF-Token")
	if svc.CSRFOK(r) {
		t.Fatal("missing csrf should fail")
	}
}
