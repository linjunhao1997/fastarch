package gitprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"cd-service/pkg/source"
)

const (
	giteaPerPage     = 50
	giteaRepoPages   = 10
	giteaBranchPages = 10
)

// Gitea 用 Gitea REST API 查询仓库与分支；APIBase 可带或不带 /api/v1。
type Gitea struct {
	apiBase string
	apiHost string
	token   string
	client  *http.Client
}

func NewGitea(apiBase, token string, timeout time.Duration) *Gitea {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = "http://127.0.0.1:3000/api/v1"
	}
	if !strings.HasSuffix(base, "/api/v1") {
		base += "/api/v1"
	}
	host := ""
	if u, err := url.Parse(base); err == nil {
		host = u.Hostname()
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Gitea{
		apiBase: base,
		apiHost: host,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: timeout},
	}
}

func (g *Gitea) Configured() bool { return g != nil && g.token != "" }

type giteaRepo struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	CloneURL      string `json:"clone_url"`
	HTMLURL       string `json:"html_url"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Description   string `json:"description"`
}

type giteaBranch struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	Commit    struct {
		ID string `json:"id"`
	} `json:"commit"`
}

type giteaMeta struct {
	DefaultBranch string `json:"default_branch"`
}

func (g *Gitea) ListRepos(ctx context.Context, query string, limit int) ([]Repo, bool, error) {
	limit = clampLimit(limit, defaultRepoLimit)
	out := make([]Repo, 0, limit)
	for page := 1; page <= giteaRepoPages; page++ {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("limit", fmt.Sprintf("%d", giteaPerPage))
		var items []giteaRepo
		if err := g.get(ctx, "/user/repos", q, &items); err != nil {
			return nil, false, err
		}
		for _, it := range items {
			r := Repo{
				FullName:      it.FullName,
				Name:          it.Name,
				CloneURL:      it.CloneURL,
				WebURL:        it.HTMLURL,
				DefaultBranch: it.DefaultBranch,
				Private:       it.Private,
				Description:   it.Description,
			}
			if !matchRepo(r, query) {
				continue
			}
			out = append(out, r)
			if len(out) >= limit {
				return out, true, nil
			}
		}
		if len(items) < giteaPerPage {
			return out, false, nil
		}
	}
	return out, true, nil
}

func (g *Gitea) ListBranches(ctx context.Context, repository, query string, limit int) ([]Branch, string, error) {
	owner, name, ok := g.parseRepo(repository)
	if !ok {
		return nil, "", fmt.Errorf("仓库 %s 不属于当前 Gitea 连接", repository)
	}
	limit = clampLimit(limit, defaultBranchLimit)
	var meta giteaMeta
	if err := g.get(ctx, fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(name)), nil, &meta); err != nil {
		return nil, "", err
	}
	out := make([]Branch, 0, limit)
	for page := 1; page <= giteaBranchPages; page++ {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("limit", fmt.Sprintf("%d", giteaPerPage))
		var items []giteaBranch
		if err := g.get(ctx, fmt.Sprintf("/repos/%s/%s/branches", url.PathEscape(owner), url.PathEscape(name)), q, &items); err != nil {
			return nil, "", err
		}
		for _, it := range items {
			if query != "" && !strings.Contains(strings.ToLower(it.Name), strings.ToLower(query)) {
				continue
			}
			out = append(out, Branch{
				Name:      it.Name,
				CommitSHA: it.Commit.ID,
				Protected: it.Protected,
				IsDefault: it.Name == meta.DefaultBranch,
			})
			if len(out) >= limit {
				return sortBranches(out), meta.DefaultBranch, nil
			}
		}
		if len(items) < giteaPerPage {
			break
		}
	}
	return sortBranches(out), meta.DefaultBranch, nil
}

func (g *Gitea) Match(repository string) bool {
	_, _, ok := g.parseRepo(repository)
	return ok
}

func (g *Gitea) parseRepo(raw string) (string, string, bool) {
	repo, err := source.NormalizeRepoURL(raw)
	if err != nil {
		return "", "", false
	}
	var host, path string
	if strings.HasPrefix(repo, "git@") {
		parts := strings.SplitN(strings.TrimPrefix(repo, "git@"), ":", 2)
		if len(parts) != 2 {
			return "", "", false
		}
		host, path = parts[0], parts[1]
	} else {
		u, err := url.Parse(repo)
		if err != nil || u.Hostname() == "" {
			return "", "", false
		}
		host, path = u.Hostname(), u.Path
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host != strings.ToLower(g.apiHost) {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	name := strings.TrimSuffix(parts[1], ".git")
	if name == "" {
		return "", "", false
	}
	return parts[0], name, true
}

func (g *Gitea) get(ctx context.Context, path string, q url.Values, out any) error {
	endpoint := g.apiBase + path
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "fastarch-cd")
	req.Header.Set("Authorization", "token "+g.token)
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Gitea 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(raw))
		var body struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &body) == nil && body.Message != "" {
			msg = body.Message
		}
		if msg == "" {
			msg = resp.Status
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return &APIError{Provider: "Gitea", Status: resp.StatusCode, Message: "Token 无效或已过期"}
		case http.StatusForbidden:
			return &APIError{Provider: "Gitea", Status: resp.StatusCode, Message: msg}
		case http.StatusNotFound:
			return &APIError{Provider: "Gitea", Status: resp.StatusCode, Message: "仓库不存在或当前 Token 无权限"}
		default:
			return &APIError{Provider: "Gitea", Status: resp.StatusCode, Message: msg}
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("解析 Gitea 响应失败：%w", err)
	}
	return nil
}
