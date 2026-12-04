package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestGenerateJWT(t *testing.T) {
	param := ClaimsParam{
		UserId:         "1001",
		Username:       "alice",
		ExpirationTime: time.Now().Add(time.Hour),
		IsAdmin:        true,
		Jti:            "jti-1",
		AdmittedAppIds: []int64{1, 2},
	}
	token, err := GenerateJWT(param)
	if err != nil {
		t.Fatalf("GenerateJWT() error = %v", err)
	}
	if token == "" {
		t.Fatal("GenerateJWT() returned empty token")
	}
	// 篡改 payload 后签名不再匹配。
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token segments = %d, want 3", len(parts))
	}
	claims, err := ParseClaims(token)
	if err != nil {
		t.Fatalf("ParseClaims() error = %v", err)
	}
	if claims.UserId != param.UserId || claims.Username != param.Username || !claims.IsAdmin {
		t.Errorf("claims mismatch: %+v", claims)
	}
	if claims.ID != param.Jti {
		t.Errorf("jti = %q, want %q", claims.ID, param.Jti)
	}
	if len(claims.AdmittedAppIds) != 2 || claims.AdmittedAppIds[0] != 1 || claims.AdmittedAppIds[1] != 2 {
		t.Errorf("admittedAppIds = %v", claims.AdmittedAppIds)
	}
	if claims.ExpiresAt == nil {
		t.Error("exp must be present")
	}
}

func TestGenerateJWTRequiresExpiration(t *testing.T) {
	if _, err := GenerateJWT(ClaimsParam{UserId: "1"}); err == nil {
		t.Error("GenerateJWT() with zero expiration should fail")
	}
}

func TestParseClaimsReject(t *testing.T) {
	valid, err := GenerateJWT(ClaimsParam{UserId: "1", ExpirationTime: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("generate valid token: %v", err)
	}

	t.Run("empty", func(t *testing.T) {
		if _, err := ParseClaims(""); err == nil {
			t.Error("empty token should be rejected")
		}
	})

	t.Run("tampered", func(t *testing.T) {
		parts := strings.Split(valid, ".")
		parts[1] = parts[1] + "x"
		if _, err := ParseClaims(strings.Join(parts, ".")); err == nil {
			t.Error("tampered payload should be rejected")
		}
	})

	t.Run("expired", func(t *testing.T) {
		expired, err := GenerateJWT(ClaimsParam{UserId: "1", ExpirationTime: time.Now().Add(-time.Hour)})
		if err != nil {
			t.Fatalf("generate expired token: %v", err)
		}
		if _, err := ParseClaims(expired); err == nil {
			t.Error("expired token should be rejected")
		}
	})

	t.Run("no_exp", func(t *testing.T) {
		claims := &CustomClaims{UserId: "1"}
		token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
		signed, err := token.SignedString(jwtSecret)
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}
		if _, err := ParseClaims(signed); err == nil {
			t.Error("token without exp should be rejected")
		}
	})

	t.Run("wrong_method", func(t *testing.T) {
		claims := &CustomClaims{
			UserId: "1",
			RegisteredClaims: jwt.RegisteredClaims{
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			},
		}
		token := jwt.NewWithClaims(jwt.SigningMethodHS384, claims)
		signed, err := token.SignedString(jwtSecret)
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}
		if _, err := ParseClaims(signed); err == nil {
			t.Error("non-HS256 token should be rejected")
		}
	})
}

func TestGetAccountIdFromJwt(t *testing.T) {
	token, err := GenerateJWT(ClaimsParam{UserId: "acct-7", ExpirationTime: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatalf("GenerateJWT: %v", err)
	}
	got, err := GetAccountIdFromJwt(token)
	if err != nil {
		t.Fatalf("GetAccountIdFromJwt() error = %v", err)
	}
	if got != "acct-7" {
		t.Errorf("GetAccountIdFromJwt() = %q, want %q", got, "acct-7")
	}
	if _, err := GetAccountIdFromJwt("garbage"); err == nil {
		t.Error("invalid token should be rejected")
	}
}

func TestIsAdminFromJwt(t *testing.T) {
	token, err := GenerateJWT(ClaimsParam{UserId: "1", ExpirationTime: time.Now().Add(time.Hour), IsAdmin: true})
	if err != nil {
		t.Fatalf("GenerateJWT: %v", err)
	}
	got, err := IsAdminFromJwt(token)
	if err != nil {
		t.Fatalf("IsAdminFromJwt() error = %v", err)
	}
	if !got {
		t.Error("IsAdminFromJwt() = false, want true")
	}
}

func TestConfigureJWTSecret(t *testing.T) {
	original := jwtSecret
	defer func() { jwtSecret = original }()

	if err := ConfigureJWTSecret("short", false); err == nil {
		t.Error("weak secret should be rejected")
	}
	if err := ConfigureJWTSecret("", true); err == nil {
		t.Error("empty secret in production should be rejected")
	}
	strong := strings.Repeat("k", minJWTSecretLength)
	if err := ConfigureJWTSecret(strong, false); err != nil {
		t.Fatalf("ConfigureJWTSecret() error = %v", err)
	}
	if string(jwtSecret) != strong {
		t.Error("secret not applied")
	}
}
