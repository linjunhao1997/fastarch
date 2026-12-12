package gitprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"cd-service/pkg/source"
)

const (
	githubPerPage     = 100
	githubRepoPages   = 5
	githubBranchPages = 5
)

// GitHub 用 GitHub REST API 查询当前 Token 可见的仓库与分支。
type GitHub struct {
	apiBase string
	apiHost string
	token   string
	client  *http.Client
}

func NewGitHub(apiBase, token string, timeout time.Duration) *GitHub {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = "https://api.github.com"
	}
	host := ""
	if u, err := url.Parse(base); err == nil {
		host = u.Hostname()
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &GitHub{
		apiBase: base,
		apiHost: host,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: timeout},
	}
}

func (g *GitHub) Configured() bool { return g != nil && g.token != "" }

type githubRepo struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	CloneURL      string `json:"clone_url"`
	HTMLURL       string `json:"html_url"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Description   string `json:"description"`
}

type githubBranch struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	Commit    struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

type githubMeta struct {
	DefaultBranch string `json:"default_branch"`
}

type APIError struct {
	Provider string
	Status   int
	Message  string
}

func (e *APIError) Error() string {
	provider := e.Provider
	if provider == "" {
		provider = "Git"
	}
	return fmt.Sprintf("%s API %d：%s", provider, e.Status, e.Message)
}

func (g *GitHub) ListRepos(ctx context.Context, query string, limit int) ([]Repo, bool, error) {
	limit = clampLimit(limit, defaultRepoLimit)
	out := make([]Repo, 0, limit)
	for page := 1; page <= githubRepoPages; page++ {
		q := url.Values{}
		q.Set("per_page", fmt.Sprintf("%d", githubPerPage))
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("sort", "updated")
		q.Set("affiliation", "owner,collaborator,organization_member")
		var items []githubRepo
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
		if len(items) < githubPerPage {
			return out, false, nil
		}
	}
	return out, true, nil
}

func (g *GitHub) ListBranches(ctx context.Context, repository, query string, limit int) ([]Branch, string, error) {
	owner, name, ok := g.parseRepo(repository)
	if !ok {
		return nil, "", fmt.Errorf("仓库 %s 不属于当前 GitHub 连接", repository)
	}
	limit = clampLimit(limit, defaultBranchLimit)
	var meta githubMeta
	if err := g.get(ctx, fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(name)), nil, &meta); err != nil {
		return nil, "", err
	}
	out := make([]Branch, 0, limit)
	for page := 1; page <= githubBranchPages; page++ {
		q := url.Values{}
		q.Set("per_page", fmt.Sprintf("%d", githubPerPage))
		q.Set("page", fmt.Sprintf("%d", page))
		var items []githubBranch
		if err := g.get(ctx, fmt.Sprintf("/repos/%s/%s/branches", url.PathEscape(owner), url.PathEscape(name)), q, &items); err != nil {
			return nil, "", err
		}
		for _, it := range items {
			if query != "" && !strings.Contains(strings.ToLower(it.Name), strings.ToLower(query)) {
				continue
			}
			out = append(out, Branch{
				Name:      it.Name,
				CommitSHA: it.Commit.SHA,
				Protected: it.Protected,
				IsDefault: it.Name == meta.DefaultBranch,
			})
			if len(out) >= limit {
				return sortBranches(out), meta.DefaultBranch, nil
			}
		}
		if len(items) < githubPerPage {
			break
		}
	}
	return sortBranches(out), meta.DefaultBranch, nil
}

func (g *GitHub) Match(repository string) bool {
	_, _, ok := g.parseRepo(repository)
	return ok
}

func (g *GitHub) parseRepo(raw string) (string, string, bool) {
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
	if host != "github.com" && host != strings.ToLower(g.apiHost) {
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

func (g *GitHub) get(ctx context.Context, path string, q url.Values, out any) error {
	endpoint := g.apiBase + path
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "fastarch-cd")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 GitHub 失败：%w", err)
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
			return &APIError{Provider: "GitHub", Status: resp.StatusCode, Message: "Token 无效或已过期"}
		case http.StatusForbidden:
			if resp.Header.Get("X-RateLimit-Remaining") == "0" {
				return &APIError{Provider: "GitHub", Status: resp.StatusCode, Message: "API 速率限制已用完，请稍后重试"}
			}
			return &APIError{Provider: "GitHub", Status: resp.StatusCode, Message: msg}
		case http.StatusNotFound:
			return &APIError{Provider: "GitHub", Status: resp.StatusCode, Message: "仓库不存在或当前 Token 无权限"}
		default:
			return &APIError{Provider: "GitHub", Status: resp.StatusCode, Message: msg}
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("解析 GitHub 响应失败：%w", err)
	}
	return nil
}

func sortBranches(items []Branch) []Branch {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].IsDefault != items[j].IsDefault {
			return items[i].IsDefault
		}
		return items[i].Name < items[j].Name
	})
	return items
}
