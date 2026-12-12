// Package gitprovider 提供流水线表单所需的仓库与分支查询。
//
// 仓库列表必须依赖托管平台 API（当前支持 GitHub）；分支列表对已知仓库
// 可以走 GitHub API，也可以回退到 `git ls-remote`，因此不要求所有仓库都
// 配 Token。
package gitprovider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cd-service/pkg/source"
)

const (
	defaultRepoLimit   = 200
	defaultBranchLimit = 200
	maxLimit           = 500
)

// Repo 是托管平台返回的可选仓库。
type Repo struct {
	FullName      string
	Name          string
	CloneURL      string
	WebURL        string
	DefaultBranch string
	Private       bool
	Description   string
}

// Branch 是仓库的一个分支。
type Branch struct {
	Name      string
	CommitSHA string
	Protected bool
	IsDefault bool
}

// ReposResult 是仓库列表查询结果；Configured=false 时前端应回退到手动 URL。
type ReposResult struct {
	Provider   string
	Configured bool
	HasMore    bool
	Message    string
	Items      []Repo
}

// BranchesResult 是分支列表查询结果。
type BranchesResult struct {
	Provider      string
	DefaultBranch string
	Message       string
	Items         []Branch
}

// Service 组合 GitHub API 与通用 git ls-remote。
type Service struct {
	provider string
	github   *GitHub
	gitea    *Gitea
	git      *GitLister
	timeout  time.Duration
}

// NewService 构造 Git 查询服务。provider 为空时默认 github；APIBase 为空时
// GitHub 用 https://api.github.com、Gitea 用 http://127.0.0.1:3000/api/v1。
func NewService(provider, apiBase, token, gitBin string, timeout time.Duration) *Service {
	name := strings.ToLower(strings.TrimSpace(provider))
	if name == "" {
		name = "github"
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	return &Service{
		provider: name,
		github:   NewGitHub(apiBase, token, timeout),
		gitea:    NewGitea(apiBase, token, timeout),
		git:      NewGitLister(gitBin, token, timeout),
		timeout:  timeout,
	}
}

func (s *Service) ListRepos(ctx context.Context, query string, limit int) (ReposResult, error) {
	var (
		items   []Repo
		hasMore bool
		err     error
	)
	switch s.provider {
	case "github":
		if !s.github.Configured() {
			return ReposResult{
				Provider: "github",
				Message:  "未配置 GitHub Token，无法列出账号仓库；可直接填写仓库地址",
			}, nil
		}
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		items, hasMore, err = s.github.ListRepos(callCtx, query, limit)
	case "gitea":
		if !s.gitea.Configured() {
			return ReposResult{
				Provider: "gitea",
				Message:  "未配置 Gitea Token，无法列出账号仓库；可直接填写仓库地址",
			}, nil
		}
		callCtx, cancel := context.WithTimeout(ctx, s.timeout)
		defer cancel()
		items, hasMore, err = s.gitea.ListRepos(callCtx, query, limit)
	default:
		return ReposResult{
			Provider: s.provider,
			Message:  fmt.Sprintf("当前 Git Provider=%s 不支持仓库列表，请直接填写仓库地址", s.provider),
		}, nil
	}
	if err != nil {
		return ReposResult{}, err
	}
	return ReposResult{
		Provider:   s.provider,
		Configured: true,
		HasMore:    hasMore,
		Items:      items,
	}, nil
}

func (s *Service) ListBranches(ctx context.Context, repository, query string, limit int) (BranchesResult, error) {
	repo, err := source.NormalizeRepoURL(repository)
	if err != nil || strings.HasPrefix(strings.ToLower(repo), "file:") {
		return BranchesResult{}, fmt.Errorf("仓库地址不合法：%s", repository)
	}
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var apiErr error
	switch s.provider {
	case "github":
		if s.github.Configured() && s.github.Match(repo) {
			items, def, err := s.github.ListBranches(callCtx, repo, query, limit)
			if err == nil {
				return BranchesResult{Provider: "github-api", DefaultBranch: def, Items: items}, nil
			}
			apiErr = err
		}
	case "gitea":
		if s.gitea.Configured() && s.gitea.Match(repo) {
			items, def, err := s.gitea.ListBranches(callCtx, repo, query, limit)
			if err == nil {
				return BranchesResult{Provider: "gitea-api", DefaultBranch: def, Items: items}, nil
			}
			apiErr = err
		}
	}

	items, def, err := s.git.ListBranches(callCtx, repo, query, limit)
	if err != nil {
		if apiErr != nil {
			return BranchesResult{}, apiErr
		}
		return BranchesResult{}, err
	}
	out := BranchesResult{Provider: "git-ls-remote", DefaultBranch: def, Items: items}
	if apiErr != nil {
		out.Message = "Git API 查询失败，已使用 git ls-remote：" + apiErr.Error()
	}
	return out, nil
}

func clampLimit(n, def int) int {
	if n <= 0 {
		return def
	}
	if n > maxLimit {
		return maxLimit
	}
	return n
}

func matchRepo(r Repo, query string) bool {
	if query == "" {
		return true
	}
	q := strings.ToLower(query)
	return strings.Contains(strings.ToLower(r.FullName), q) ||
		strings.Contains(strings.ToLower(r.Name), q) ||
		strings.Contains(strings.ToLower(r.Description), q)
}
