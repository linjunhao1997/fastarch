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
)

var pipelineCodePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (s *ReleaseService) CreatePipeline(_ context.Context, in *cd_v1.PipelineInput) (*cd_v1.Pipeline, error) {
	if err := s.validatePipeline(in); err != nil {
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
		RepoURL:            strings.TrimSpace(in.GetRepoUrl()),
		BranchFilter:       strings.TrimSpace(in.GetBranchFilter()),
		VersionStrategy:    versionStrategyOr(in.GetVersionStrategy()),
		WebhookEnvironment: strings.TrimSpace(in.GetWebhookEnvironment()),
		WebhookSecret:      in.GetWebhookSecret(),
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
	if err := s.validatePipeline(in); err != nil {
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
		"repo_url":            strings.TrimSpace(in.GetRepoUrl()),
		"branch_filter":       strings.TrimSpace(in.GetBranchFilter()),
		"version_strategy":    versionStrategyOr(in.GetVersionStrategy()),
		"webhook_environment": strings.TrimSpace(in.GetWebhookEnvironment()),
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

func (s *ReleaseService) validatePipeline(in *cd_v1.PipelineInput) error {
	code := strings.TrimSpace(in.GetCode())
	if !pipelineCodePattern.MatchString(code) {
		return status.Errorf(codes.InvalidArgument, "code 需匹配 ^[A-Za-z0-9._-]{1,64}$，当前为 %q", code)
	}
	if code != in.GetCode() {
		return status.Error(codes.InvalidArgument, "code 不能包含首尾空白")
	}
	if strings.TrimSpace(in.GetName()) == "" {
		return status.Error(codes.InvalidArgument, "name 不能为空")
	}
	image := strings.TrimSpace(in.GetImage())
	if image == "" || strings.ContainsAny(image, " \t\r\n") {
		return status.Error(codes.InvalidArgument, "image 不能为空且不能含空白")
	}
	if in.GetContainerPort() < 1 || in.GetContainerPort() > 65535 {
		return status.Error(codes.InvalidArgument, "container_port 需在 1-65535")
	}
	if hp := strings.TrimSpace(in.GetHealthPath()); hp != "" && !strings.HasPrefix(hp, "/") {
		return status.Error(codes.InvalidArgument, "health_path 需以 / 开头")
	}
	switch in.GetVersionStrategy() {
	case "", "commit", "tag":
	default:
		return status.Error(codes.InvalidArgument, "version_strategy 仅支持 commit/tag")
	}
	if secret := in.GetWebhookSecret(); secret != "" && len(secret) < 16 {
		return status.Error(codes.InvalidArgument, "webhook_secret 长度至少 16")
	}
	return s.validateBuildContext(in.GetCode(), in.GetBuildContext())
}

// validateBuildContext 只做词法校验：构建上下文必须在 work_dir 内，且不能逃逸。
func (s *ReleaseService) validateBuildContext(code, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return status.Error(codes.InvalidArgument, "build_context 不能为空")
	}
	if strings.Contains(raw, "..") {
		return status.Error(codes.InvalidArgument, "build_context 不能包含 ..")
	}
	workAbs, err := filepath.Abs(s.workDir)
	if err != nil {
		return status.Errorf(codes.Internal, "解析 work_dir 失败: %v", err)
	}
	clean := filepath.Clean(raw)
	ctxAbs := clean
	if !filepath.IsAbs(clean) {
		ctxAbs = filepath.Join(workAbs, clean)
	}
	ctxAbs, err = filepath.Abs(ctxAbs)
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "解析 build_context 失败: %v", err)
	}
	rel, err := filepath.Rel(workAbs, ctxAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return status.Errorf(codes.InvalidArgument, "流水线 %s 的 build_context 超出 work_dir", code)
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
