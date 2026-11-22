package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"cd-service/conf"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrNoAdmission  = errors.New("no admission")
	ErrCSRF         = errors.New("csrf")
)

// Claims 是 IAM 签发的 JWT 负载，字段名与 iam-service 保持一致。
type Claims struct {
	UserID         string  `json:"userId"`
	Username       string  `json:"username"`
	Roles          string  `json:"roles"`
	IsAdmin        bool    `json:"isAdmin"`
	AdmittedAppIDs []int64 `json:"admittedAppIds"`
	jwt.RegisteredClaims
}

// Identity 是 CICD 内部使用的登录身份与权限快照。
type Identity struct {
	UserID     string `json:"user_id"`
	Username   string `json:"username"`
	IsAdmin    bool   `json:"is_admin"`
	CanRun     bool   `json:"can_run"`
	CanApprove bool   `json:"can_approve"`
	AuthMode   string `json:"auth_mode"`
}

// Service 是认证深模块：JWT 校验、Cookie/CSRF 会话都收在这里。
type Service struct {
	cfg       conf.IAMConfig
	approvers map[string]bool
}

func New(cfg conf.IAMConfig) *Service {
	if cfg.SessionCookie == "" {
		cfg.SessionCookie = "cicd_session"
	}
	if cfg.CSRFCookie == "" {
		cfg.CSRFCookie = "cicd_csrf"
	}
	s := &Service{cfg: cfg, approvers: map[string]bool{}}
	for _, name := range cfg.ApproverUsernames {
		s.approvers[strings.ToLower(strings.TrimSpace(name))] = true
	}
	return s
}

func (s *Service) SessionCookie() string { return s.cfg.SessionCookie }
func (s *Service) CSRFCookie() string    { return s.cfg.CSRFCookie }

// VerifyToken 校验签名、有效期与应用准入，返回身份与权限。
func (s *Service) VerifyToken(tokenString string) (*Identity, error) {
	if strings.TrimSpace(tokenString) == "" || s.cfg.JWTSecret == "" {
		return nil, ErrUnauthorized
	}
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %s", t.Method.Alg())
		}
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %s", t.Method.Alg())
		}
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(), jwt.WithLeeway(30*time.Second))
	if err != nil || !token.Valid {
		return nil, ErrUnauthorized
	}
	if claims.Username == "" {
		return nil, ErrUnauthorized
	}
	admitted := claims.IsAdmin
	if !admitted {
		for _, id := range claims.AdmittedAppIDs {
			if id == s.cfg.AppID {
				admitted = true
				break
			}
		}
	}
	if !admitted {
		return nil, ErrNoAdmission
	}
	canApprove := claims.IsAdmin || s.approvers[strings.ToLower(claims.Username)]
	return &Identity{
		UserID:     claims.UserID,
		Username:   claims.Username,
		IsAdmin:    claims.IsAdmin,
		CanRun:     true,
		CanApprove: canApprove,
		AuthMode:   "iam",
	}, nil
}

// IdentityFromRequest 先看 Authorization: Bearer，再看会话 Cookie。
func (s *Service) IdentityFromRequest(r *http.Request) (*Identity, error) {
	if h := strings.TrimSpace(r.Header.Get("Authorization")); h != "" {
		if len(h) < 7 || !strings.EqualFold(h[:7], "Bearer ") {
			return nil, ErrUnauthorized
		}
		id, err := s.VerifyToken(strings.TrimSpace(h[7:]))
		if err != nil {
			return nil, err
		}
		id.AuthMode = "bearer"
		return id, nil
	}
	c, err := r.Cookie(s.cfg.SessionCookie)
	if err != nil || c.Value == "" {
		return nil, ErrUnauthorized
	}
	id, err := s.VerifyToken(c.Value)
	if err != nil {
		return nil, err
	}
	id.AuthMode = "iam"
	return id, nil
}

// SSOTokenFromRequest 读取同主机统一控制台 Cookie，并校验为可准入 CICD 的 IAM token。
// 该能力只用于显式 SSO 进入（/?sso=1），不能替代日常 cicd_session。
func (s *Service) SSOTokenFromRequest(r *http.Request) (string, error) {
	if strings.TrimSpace(s.cfg.SSOCookie) == "" {
		return "", ErrUnauthorized
	}
	c, err := r.Cookie(s.cfg.SSOCookie)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return "", ErrUnauthorized
	}
	if _, err := s.VerifyToken(c.Value); err != nil {
		return "", err
	}
	return c.Value, nil
}

// Issue 写入 HttpOnly 会话 Cookie 与可被前端读取的 CSRF Cookie。
func (s *Service) Issue(w http.ResponseWriter, token string) {
	maxAge := 1800
	http.SetCookie(w, &http.Cookie{
		Name: s.cfg.SessionCookie, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.cfg.CookieSecure, MaxAge: maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name: s.cfg.CSRFCookie, Value: randomHex(), Path: "/", HttpOnly: false,
		SameSite: http.SameSiteLaxMode, Secure: s.cfg.CookieSecure, MaxAge: maxAge,
	})
}

func (s *Service) Clear(w http.ResponseWriter) {
	for _, name := range []string{s.cfg.SessionCookie, s.cfg.CSRFCookie} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: "", Path: "/", HttpOnly: name == s.cfg.SessionCookie,
			SameSite: http.SameSiteLaxMode, Secure: s.cfg.CookieSecure, MaxAge: -1,
		})
	}
}

// CSRFOK 校验双提交 Cookie：请求头必须与 Cookie 常量时间相等。
func (s *Service) CSRFOK(r *http.Request) bool {
	c, err := r.Cookie(s.cfg.CSRFCookie)
	if err != nil || c.Value == "" {
		return false
	}
	h := r.Header.Get("X-CSRF-Token")
	if h == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(h), []byte(c.Value)) == 1
}

func randomHex() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
