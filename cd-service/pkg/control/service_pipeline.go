package control

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/model"
	"cd-service/pkg/source"
)

var pipelineCodePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (s *ReleaseService) CreatePipeline(_ context.Context, in *cd_v1.PipelineInput) (*cd_v1.Pipeline, error) {
	repo, err := s.validatePipeline(in)
	if err != nil {
		return nil, err
	}
	var count int64
	if err := s.db.Model(&model.Pipeline{}).Where("code = ?", in.GetCode()).Count(&count).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if count > 0 {
		return nil, status.Errorf(codes.AlreadyExists, "流水线 %s 已存在", in.GetCode())
	}
	p := model.Pipeline{
		Code:               in.GetCode(),
		Name:               strings.TrimSpace(in.GetName()),
		Image:              strings.TrimSpace(in.GetImage()),
		BuildContext:       filepath.Clean(strings.TrimSpace(in.GetBuildContext())),
		ContainerPort:      int(in.GetContainerPort()),
		HealthPath:         healthPathOr(in.GetHealthPath()),
		Description:        in.GetDescription(),
		Enabled:            in.GetEnabled(),
		RepoURL:            repo,
		BranchFilter:       strings.TrimSpace(in.GetBranchFilter()),
		VersionStrategy:    versionStrategyOr(in.GetVersionStrategy()),
		WebhookEnvironment: strings.TrimSpace(in.GetWebhookEnvironment()),
		WebhookSecret:      in.GetWebhookSecret(),
		NotifyOnSuccess:    in.GetNotifyOnSuccess(),
		Manifest:           strings.TrimSpace(in.GetManifest()),
		Layout:             strings.TrimSpace(in.GetLayout()),
		CreateTime:         timeNow(),
		UpdateTime:         timeNow(),
	}
	if err := s.db.Create(&p).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	p.WebhookConfigured = p.WebhookSecret != ""
	return toPBPipeline(p), nil
}

func (s *ReleaseService) UpdatePipeline(_ context.Context, req *cd_v1.UpdatePipelineRequest) (*cd_v1.Pipeline, error) {
	in := req.GetPipeline()
	if in == nil {
		return nil, status.Error(codes.InvalidArgument, "缺少 pipeline")
	}
	// code 以路径为准且不可改，忽略 body 里的同名字段。
	in.Code = req.GetCode()
	repo, err := s.validatePipeline(in)
	if err != nil {
		return nil, err
	}
	var p model.Pipeline
	if err := s.db.Where("code = ?", req.GetCode()).First(&p).Error; err != nil {
		return nil, releaseError(err)
	}
	updates := map[string]any{
		"name":                strings.TrimSpace(in.GetName()),
		"image":               strings.TrimSpace(in.GetImage()),
		"build_context":       filepath.Clean(strings.TrimSpace(in.GetBuildContext())),
		"container_port":      int(in.GetContainerPort()),
		"health_path":         healthPathOr(in.GetHealthPath()),
		"description":         in.GetDescription(),
		"enabled":             in.GetEnabled(),
		"repo_url":            repo,
		"branch_filter":       strings.TrimSpace(in.GetBranchFilter()),
		"version_strategy":    versionStrategyOr(in.GetVersionStrategy()),
		"webhook_environment": strings.TrimSpace(in.GetWebhookEnvironment()),
		"notify_on_success":   in.GetNotifyOnSuccess(),
		"manifest":            strings.TrimSpace(in.GetManifest()),
		"layout":              strings.TrimSpace(in.GetLayout()),
		"update_time":         timeNow(),
	}
	if secret := in.GetWebhookSecret(); secret != "" {
		updates["webhook_secret"] = secret
	}
	if err := s.db.Model(&p).Updates(updates).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if err := s.db.Where("code = ?", req.GetCode()).First(&p).Error; err != nil {
		return nil, releaseError(err)
	}
	p.WebhookConfigured = p.WebhookSecret != ""
	return toPBPipeline(p), nil
}

func (s *ReleaseService) DisablePipeline(_ context.Context, req *cd_v1.DisablePipelineRequest) (*emptypb.Empty, error) {
	var p model.Pipeline
	if err := s.db.Where("code = ?", req.GetCode()).First(&p).Error; err != nil {
		return nil, releaseError(err)
	}
	var active int64
	if err := s.db.Model(&model.Run{}).
		Where("pipeline_id = ? AND status IN ?", p.ID,
			[]string{model.RunStatusPending, model.RunStatusRunning, model.RunStatusAwaitingApproval}).
		Count(&active).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if active > 0 {
		return nil, status.Errorf(codes.FailedPrecondition, "流水线 %s 还有 %d 个进行中的运行，无法停用", p.Code, active)
	}
	if err := s.db.Model(&p).Updates(map[string]any{"enabled": false, "update_time": timeNow()}).Error; err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &emptypb.Empty{}, nil
}

func (s *ReleaseService) validatePipeline(in *cd_v1.PipelineInput) (string, error) {
	code := strings.TrimSpace(in.GetCode())
	if !pipelineCodePattern.MatchString(code) {
		return "", status.Errorf(codes.InvalidArgument, "code 需匹配 ^[A-Za-z0-9._-]{1,64}$，当前为 %q", code)
	}
	if code != in.GetCode() {
		return "", status.Error(codes.InvalidArgument, "code 不能包含首尾空白")
	}
	if strings.TrimSpace(in.GetName()) == "" {
		return "", status.Error(codes.InvalidArgument, "name 不能为空")
	}
	image := strings.TrimSpace(in.GetImage())
	if image == "" || strings.ContainsAny(image, " \t\r\n") {
		return "", status.Error(codes.InvalidArgument, "image 不能为空且不能含空白")
	}
	if in.GetContainerPort() < 1 || in.GetContainerPort() > 65535 {
		return "", status.Error(codes.InvalidArgument, "container_port 需在 1-65535")
	}
	if hp := strings.TrimSpace(in.GetHealthPath()); hp != "" && !strings.HasPrefix(hp, "/") {
		return "", status.Error(codes.InvalidArgument, "health_path 需以 / 开头")
	}
	switch in.GetVersionStrategy() {
	case "", "commit", "tag":
	default:
		return "", status.Error(codes.InvalidArgument, "version_strategy 仅支持 commit/tag")
	}
	if secret := in.GetWebhookSecret(); secret != "" && len(secret) < 16 {
		return "", status.Error(codes.InvalidArgument, "webhook_secret 长度至少 16")
	}
	repo, err := source.NormalizeRepoURL(in.GetRepoUrl())
	if err != nil || strings.HasPrefix(strings.ToLower(repo), "file:") {
		return "", status.Error(codes.InvalidArgument, "repo_url 必须是 http(s)/ssh/git 仓库地址")
	}
	if len(repo) > 255 {
		return "", status.Error(codes.InvalidArgument, "repo_url 过长")
	}
	layout, err := s.resolveLayout(in.GetLayout(), strings.TrimSpace(in.GetManifest()))
	if err != nil {
		return "", err
	}
	in.Layout = layout
	if layout == model.LayoutMonorepo {
		if strings.TrimSpace(in.GetManifest()) == "" {
			return "", status.Error(codes.InvalidArgument, "仓库形态为单仓多服务时必须填服务清单（manifest）")
		}
		// monorepo 模式没有单一服务目录，构造上下文固定仓库根。
		if strings.TrimSpace(in.GetBuildContext()) == "" {
			in.BuildContext = "."
		}
	} else if strings.TrimSpace(in.GetManifest()) != "" {
		return "", status.Error(codes.InvalidArgument, "仓库形态为单仓单服务时不支持服务清单（manifest）")
	}
	if mf := strings.TrimSpace(in.GetManifest()); mf != "" {
		if strings.Contains(mf, "..") || filepath.IsAbs(mf) || filepath.VolumeName(mf) != "" {
			return "", status.Error(codes.InvalidArgument, "manifest 必须是仓库内相对路径")
		}
		in.Manifest = mf
	}
	if err := validateBuildContext(in.GetCode(), in.GetBuildContext()); err != nil {
		return "", err
	}
	return repo, nil
}

// resolveLayout 校验仓库形态取值是否在字典 repo_layout 里；
// 留空时按服务清单是否存在推断，保证老调用方不改也能用。
func (s *ReleaseService) resolveLayout(raw, manifest string) (string, error) {
	layout := strings.TrimSpace(raw)
	if layout == "" {
		if manifest != "" {
			return model.LayoutMonorepo, nil
		}
		return model.LayoutPolyrepo, nil
	}
	var n int64
	err := s.db.Table("t_dict_item AS i").
		Joins("JOIN t_dict_type AS t ON t.id = i.type_id").
		Where("t.code = ? AND i.value = ? AND i.status = ?", "repo_layout", layout, "enabled").
		Count(&n).Error
	if err != nil {
		return "", status.Error(codes.Internal, err.Error())
	}
	if n == 0 {
		return "", status.Errorf(codes.InvalidArgument, "layout 取值需来自字典 repo_layout，当前为 %q", layout)
	}
	return layout, nil
}

// validateBuildContext 校验仓库内相对路径：不允许绝对路径，也不允许用 .. 逃逸仓库根。
func validateBuildContext(code, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return status.Error(codes.InvalidArgument, "build_context 不能为空")
	}
	if strings.Contains(raw, "..") || filepath.IsAbs(raw) || filepath.VolumeName(raw) != "" {
		return status.Errorf(codes.InvalidArgument, "流水线 %s 的 build_context 必须是仓库内相对路径", code)
	}
	clean := filepath.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return status.Errorf(codes.InvalidArgument, "流水线 %s 的 build_context 超出仓库根", code)
	}
	return nil
}

func healthPathOr(p string) string {
	if strings.TrimSpace(p) == "" {
		return "/healthz"
	}
	return strings.TrimSpace(p)
}

func versionStrategyOr(v string) string {
	if v == "" {
		return "commit"
	}
	return v
}

func timeNow() time.Time {
	return time.Now()
}
