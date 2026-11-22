package iam

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPasswordAuthSuccess(t *testing.T) {
	var gotApp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotApp = r.Header.Get("x-fa-app-code")
		if r.URL.Path != "/authentication/password-auth" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["identifier"] != "cicd_admin" || req["password"] != "cicd-2026" {
			t.Errorf("body = %+v", req)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"accessToken": "jwt-token"})
	}))
	defer srv.Close()

	tok, err := NewClient(srv.URL, "cicd").PasswordAuth(context.Background(), "cicd_admin", "cicd-2026")
	if err != nil {
		t.Fatalf("PasswordAuth: %v", err)
	}
	if tok != "jwt-token" || gotApp != "cicd" {
		t.Fatalf("token=%q app=%q", tok, gotApp)
	}
}

func TestPasswordAuthInvalidCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"code":"invalid"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, "cicd").PasswordAuth(context.Background(), "bad", "bad")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
}

func TestPasswordAuthUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, "cicd").PasswordAuth(context.Background(), "u", "p")
	if !errors.Is(err, ErrIAMUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestPasswordAuthEmptyToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"accessToken": ""})
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, "cicd").PasswordAuth(context.Background(), "u", "p")
	if !errors.Is(err, ErrIAMUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
