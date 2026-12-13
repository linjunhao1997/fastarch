package control

import (
	"context"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/gitprovider"
	"cd-service/pkg/source"
)

const (
	defaultGitLimit = 200
	maxGitLimit     = 500
)

func (s *ReleaseService) ListGitRepos(ctx context.Context, req *cd_v1.ListGitReposRequest) (*cd_v1.ListGitReposResponse, error) {
	if s.git == nil {
		return &cd_v1.ListGitReposResponse{
			Provider: "none",
			Message:  "未配置 Git 连接，请直接填写仓库地址",
		}, nil
	}
	res, err := s.git.ListRepos(ctx, strings.TrimSpace(req.GetQuery()), gitLimit(req.GetLimit()))
	if err != nil {
		return nil, gitError(err)
	}
	items := make([]*cd_v1.GitRepo, 0, len(res.Items))
	for _, r := range res.Items {
		items = append(items, &cd_v1.GitRepo{
			FullName:      r.FullName,
			Name:          r.Name,
			CloneUrl:      source.RewriteCloneBase(r.CloneURL, s.mgr.CloneBase()),
			WebUrl:        r.WebURL,
			DefaultBranch: r.DefaultBranch,
			Private:       r.Private,
			Description:   r.Description,
		})
	}
	return &cd_v1.ListGitReposResponse{
		Items:      items,
		Provider:   res.Provider,
		Configured: res.Configured,
		HasMore:    res.HasMore,
		Message:    res.Message,
	}, nil
}

func (s *ReleaseService) ListGitBranches(ctx context.Context, req *cd_v1.ListGitBranchesRequest) (*cd_v1.ListGitBranchesResponse, error) {
	repo := strings.TrimSpace(req.GetRepository())
	if _, err := source.NormalizeRepoURL(repo); err != nil || strings.HasPrefix(strings.ToLower(repo), "file:") {
		return nil, status.Error(codes.InvalidArgument, "repository 必须是 http(s)/ssh/git 仓库地址")
	}
	if s.git == nil {
		return &cd_v1.ListGitBranchesResponse{Message: "未配置 Git 连接"}, nil
	}
	res, err := s.git.ListBranches(ctx, repo, strings.TrimSpace(req.GetQuery()), gitLimit(req.GetLimit()))
	if err != nil {
		return nil, gitError(err)
	}
	items := make([]*cd_v1.GitBranch, 0, len(res.Items))
	for _, b := range res.Items {
		items = append(items, &cd_v1.GitBranch{
			Name:      b.Name,
			CommitSha: b.CommitSHA,
			Protected: b.Protected,
			IsDefault: b.IsDefault,
		})
	}
	return &cd_v1.ListGitBranchesResponse{
		Items:         items,
		DefaultBranch: res.DefaultBranch,
		Provider:      res.Provider,
		Message:       res.Message,
	}, nil
}

func gitLimit(n int32) int {
	if n <= 0 {
		return defaultGitLimit
	}
	if int(n) > maxGitLimit {
		return maxGitLimit
	}
	return int(n)
}

func gitError(err error) error {
	if _, ok := err.(*gitprovider.APIError); ok {
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	return status.Error(codes.Internal, err.Error())
}
