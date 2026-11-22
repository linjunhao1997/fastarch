package iam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrIAMUnavailable     = errors.New("iam unavailable")
)

// Client 只封装 CICD 需要的 IAM 密码登录接口。
type Client struct {
	baseURL string
	appCode string
	http    *http.Client
}

func NewClient(baseURL, appCode string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		appCode: appCode,
		http: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

type passwordAuthReq struct {
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

type passwordAuthResp struct {
	AccessToken string `json:"accessToken"`
}

// PasswordAuth 调 IAM 登录，返回 access token；不保存用户密码。
func (c *Client) PasswordAuth(ctx context.Context, identifier, password string) (string, error) {
	body, err := json.Marshal(passwordAuthReq{Identifier: identifier, Password: password})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/authentication/password-auth", bytes.NewReader(body))
	if err != nil {
		return "", ErrIAMUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-fa-app-code", c.appCode)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", ErrIAMUnavailable
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", ErrInvalidCredentials
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return "", fmt.Errorf("%w: status %d", ErrIAMUnavailable, resp.StatusCode)
	}
	var out passwordAuthResp
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return "", ErrIAMUnavailable
	}
	return out.AccessToken, nil
}
