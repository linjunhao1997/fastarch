package control

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"gorm.io/gorm"

	"github.com/linjunhao1997/contrib/pkg/authz"
	cd_v1 "github.com/linjunhao1997/idl/pb/cd"

	"cd-service/pkg/gitprovider"
	"cd-service/pkg/model"
	"cd-service/pkg/release"
)

const (
	defaultRunLimit = 10
	maxRunLimit     = 100
	timeLayout      = "2006-01-02 15:04:05"
)

// ReleaseService 实现 cd.v1.ReleaseService：把原 8084 发布控制台的流水线、
// 环境、运行记录、审批/拒绝、回滚与 Webhook 审计搬进管控面。
type ReleaseService struct {
	mgr *release.Manager
	db  *gorm.DB
	git *gitprovider.Service
}

// NewReleaseService 构造发布链路服务。
func NewReleaseService(mgr *release.Manager, db *gorm.DB, git *gitprovider.Service) *ReleaseService {
	return &ReleaseService{mgr: mgr, db: db, git: git}
}

func (s *ReleaseService) ListPipelines(ctx context.Context, _ *emptypb.Empty) (*cd_v1.ListPipelinesResponse, error) {
	items, err := s.mgr.Pipelines()
	if err != nil {
		return nil, releaseError(err)
	}
	out := make([]*cd_v1.Pipeline, 0, len(items))
	for _, p := range items {
		out = append(out, toPBPipeline(p))
	}
	return &cd_v1.ListPipelinesResponse{Items: out}, nil
}

func (s *ReleaseService) ListEnvironments(ctx context.Context, _ *emptypb.Empty) (*cd_v1.ListEnvironmentsResponse, error) {
	items, err := s.mgr.Environments()
	if err != nil {
		return nil, releaseError(err)
	}
	out := make([]*cd_v1.Environment, 0, len(items))
	for _, e := range items {
		out = append(out, toPBEnvironment(e))
	}
	return &cd_v1.ListEnvironmentsResponse{Items: out}, nil
}

func (s *ReleaseService) ListRuns(ctx context.Context, req *cd_v1.ListRunsRequest) (*cd_v1.ListRunsResponse, error) {
	limit := clampLimit(req.GetLimit())
	runs, err := s.mgr.Runs(limit)
	if err != nil {
		return nil, releaseError(err)
	}
	pipelines, envs, err := s.codeMaps()
	if err != nil {
		return nil, releaseError(err)
	}
	out := make([]*cd_v1.Run, 0, len(runs))
	for _, r := range runs {
		out = append(out, toPBRun(r, pipelines, envs))
	}
	return &cd_v1.ListRunsResponse{Items: out}, nil
}

func (s *ReleaseService) GetRun(ctx context.Context, req *cd_v1.GetRunRequest) (*cd_v1.RunDetail, error) {
	d, err := s.mgr.RunDetail(req.GetId())
	if err != nil {
		return nil, releaseError(err)
	}
	pipelines, envs, err := s.codeMaps()
	if err != nil {
		return nil, releaseError(err)
	}
	out := &cd_v1.RunDetail{
		Run:         toPBRun(d.Run, pipelines, envs),
		Pipeline:    toPBPipeline(d.Pipeline),
		Environment: toPBEnvironment(d.Environment),
		Log:         d.Run.Log,
		Stages:      toPBRunStages(d.Stages),
		Artifacts:   toPBArtifacts(d.Artifacts),
	}
	if d.Approval != nil {
		out.Approval = &cd_v1.Approval{
			Status:    d.Approval.Status,
			Comment:   d.Approval.Comment,
			Approver:  d.Approval.Approver,
			DecidedAt: formatTimePtr(d.Approval.DecidedAt),
		}
		out.ApprovalPending = d.Approval.Status == "pending"
	}
	return out, nil
}

// RetryNotify 重发某次运行的通知：按运行上记的发送记录 id 触发消息中心重投。
func (s *ReleaseService) RetryNotify(ctx context.Context, req *cd_v1.GetRunRequest) (*cd_v1.Notification, error) {
	res, err := s.mgr.RetryNotify(ctx, req.GetId())
	if err != nil {
		return nil, releaseError(err)
	}
	return &cd_v1.Notification{
		Status:     res.Status,
		Channel:    res.Channel,
		RecordId:   res.RecordID,
		Error:      res.Error,
		Time:       time.Now().Format(timeLayout),
		RetryCount: int32(res.RetryCount),
	}, nil
}

func (s *ReleaseService) CreateRun(ctx context.Context, req *cd_v1.CreateRunRequest) (*cd_v1.Run, error) {	run, err := s.mgr.CreateRun(req.GetPipeline(), req.GetEnvironment(), req.GetVersion(), operatorOf(ctx))
	if err != nil {
		return nil, releaseError(err)
	}
	pipelines, envs, err := s.codeMaps()
	if err != nil {
		return nil, releaseError(err)
	}
	return toPBRun(*run, pipelines, envs), nil
}

func (s *ReleaseService) ApproveRun(ctx context.Context, req *cd_v1.ApproveRunRequest) (*emptypb.Empty, error) {
	if err := s.mgr.Approve(req.GetId(), operatorOf(ctx), req.GetComment()); err != nil {
		return nil, releaseError(err)
	}
	return &emptypb.Empty{}, nil
}

func (s *ReleaseService) RejectRun(ctx context.Context, req *cd_v1.RejectRunRequest) (*emptypb.Empty, error) {
	if err := s.mgr.Reject(req.GetId(), operatorOf(ctx), req.GetComment()); err != nil {
		return nil, releaseError(err)
	}
	return &emptypb.Empty{}, nil
}

// RetryRun 从失败阶段续跑；返回的 Run 已经切到 running 并指向重试起始阶段。
func (s *ReleaseService) RetryRun(ctx context.Context, req *cd_v1.RetryRunRequest) (*cd_v1.Run, error) {
	run, err := s.mgr.RetryRun(req.GetId(), operatorOf(ctx))
	if err != nil {
		return nil, releaseError(err)
	}
	pipelines, envs, err := s.codeMaps()
	if err != nil {
		return nil, releaseError(err)
	}
	return toPBRun(*run, pipelines, envs), nil
}

func (s *ReleaseService) Rollback(ctx context.Context, req *cd_v1.RollbackRequest) (*cd_v1.Run, error) {
	run, err := s.mgr.Rollback(req.GetEnvironment(), operatorOf(ctx))
	if err != nil {
		return nil, releaseError(err)
	}
	pipelines, envs, err := s.codeMaps()
	if err != nil {
		return nil, releaseError(err)
	}
	return toPBRun(*run, pipelines, envs), nil
}

func (s *ReleaseService) ListWebhookEvents(ctx context.Context, req *cd_v1.ListWebhookEventsRequest) (*cd_v1.ListWebhookEventsResponse, error) {
	events, err := s.mgr.WebhookEvents(clampLimit(req.GetLimit()))
	if err != nil {
		return nil, releaseError(err)
	}
	pipelines, _, err := s.codeMaps()
	if err != nil {
		return nil, releaseError(err)
	}
	out := make([]*cd_v1.WebhookEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, &cd_v1.WebhookEvent{
			Id:         ev.ID,
			Pipeline:   pipelines[ev.PipelineID],
			Provider:   ev.Provider,
			Event:      ev.Event,
			Repo:       ev.Repo,
			Ref:        ev.Ref,
			Branch:     ev.Branch,
			Tag:        ev.Tag,
			CommitSha:  ev.CommitSHA,
			Version:    ev.Version,
			RunId:      ev.RunID,
			Status:     ev.Status,
			Message:    ev.Message,
			CreateTime: ev.CreateTime.Format(timeLayout),
		})
	}
	return &cd_v1.ListWebhookEventsResponse{Items: out}, nil
}

func (s *ReleaseService) GetReleaseOverview(ctx context.Context, _ *emptypb.Empty) (*cd_v1.ReleaseOverview, error) {
	o, err := s.mgr.Overview()
	if err != nil {
		return nil, releaseError(err)
	}
	return &cd_v1.ReleaseOverview{
		Pipelines:        int32(lenOf(o["pipelines"])),
		Environments:     int32(lenOf(o["environments"])),
		PendingApprovals: int32(numberOf(o["pending_approvals"])),
		Runs:             int32(lenOf(o["runs"])),
	}, nil
}

// codeMaps 返回 pipeline/env id → code 的映射，供运行记录展示可读 code。
func (s *ReleaseService) codeMaps() (map[int64]string, map[int64]string, error) {
	var pipelines []model.Pipeline
	if err := s.db.Find(&pipelines).Error; err != nil {
		return nil, nil, err
	}
	var envs []model.Environment
	if err := s.db.Find(&envs).Error; err != nil {
		return nil, nil, err
	}
	pm := make(map[int64]string, len(pipelines))
	for _, p := range pipelines {
		pm[p.ID] = p.Code
	}
	em := make(map[int64]string, len(envs))
	for _, e := range envs {
		em[e.ID] = e.Code
	}
	return pm, em, nil
}

func toPBPipeline(p model.Pipeline) *cd_v1.Pipeline {
	return &cd_v1.Pipeline{
		Id:                 p.ID,
		Code:               p.Code,
		Name:               p.Name,
		Image:              p.Image,
		BuildContext:       p.BuildContext,
		ContainerPort:      int32(p.ContainerPort),
		HealthPath:         p.HealthPath,
		Description:        p.Description,
		Enabled:            p.Enabled,
		RepoUrl:            p.RepoURL,
		BranchFilter:       p.BranchFilter,
		VersionStrategy:    p.VersionStrategy,
		WebhookEnvironment: p.WebhookEnvironment,
		WebhookConfigured:  p.WebhookConfigured,
		NotifyOnSuccess:    p.NotifyOnSuccess,
		Manifest:           p.Manifest,
		Layout:             p.EffectiveLayout(),
		CreateTime:         p.CreateTime.Format(timeLayout),
	}
}

func toPBEnvironment(e model.Environment) *cd_v1.Environment {
	return &cd_v1.Environment{
		Code:             e.Code,
		Name:             e.Name,
		Runtime:          e.Runtime,
		Url:              e.URL,
		Port:             int32(e.Port),
		RequiresApproval: e.RequiresApproval,
		CurrentVersion:   e.CurrentVersion,
		PreviousVersion:  e.PreviousVersion,
		Status:           e.Status,
	}
}

func toPBRun(r model.Run, pipelines, envs map[int64]string) *cd_v1.Run {
	out := &cd_v1.Run{
		Id:          r.ID,
		Pipeline:    pipelines[r.PipelineID],
		Environment: envs[r.EnvironmentID],
		Kind:        r.Kind,
		Version:     r.Version,
		Image:       r.Image,
		Status:      r.Status,
		Stage:       r.Stage,
		Error:       r.Error,
		Operator:    r.Operator,
		SourceRef:   r.SourceRef,
		CommitSha:   r.CommitSHA,
		StartedAt:   formatTimePtr(r.StartedAt),
		FinishedAt:  formatTimePtr(r.FinishedAt),
		CreateTime:  r.CreateTime.Format(timeLayout),
	}
	// 通知结果只在发过（或正在发）时才回填，避免老运行记录显示成一条空状态。
	if r.NotifyStatus != "" {
		out.Notification = &cd_v1.Notification{
			Status:     r.NotifyStatus,
			Channel:    r.NotifyChannel,
			RecordId:   r.NotifyRecordID,
			Error:      r.NotifyError,
			Time:       formatTimePtr(r.NotifyTime),
			RetryCount: r.NotifyRetryCount,
		}
	}
	return out
}

func toPBRunStages(stages []model.RunStage) []*cd_v1.RunStage {
	out := make([]*cd_v1.RunStage, 0, len(stages))
	for _, st := range stages {
		out = append(out, &cd_v1.RunStage{
			Id:          st.ID,
			Name:        st.Name,
			Status:      st.Status,
			Log:         st.Log,
			Error:       st.Error,
			StartedAt:   formatTimePtr(st.StartedAt),
			FinishedAt:  formatTimePtr(st.FinishedAt),
			Seq:         int32(st.Seq),
			OutputsJson: st.OutputsJSON,
		})
	}
	return out
}

// toPBArtifacts 把产物台账转成前端可直接展示的列表。
func toPBArtifacts(items []model.Artifact) []*cd_v1.Artifact {
	out := make([]*cd_v1.Artifact, 0, len(items))
	for _, a := range items {
		out = append(out, &cd_v1.Artifact{
			Stage:      a.Stage,
			Kind:       a.Kind,
			Name:       a.Name,
			Ref:        a.Ref,
			Digest:     a.Digest,
			SizeBytes:  a.SizeBytes,
			MetaJson:   a.MetaJSON,
			CreateTime: formatTime(a.CreateTime),
		})
	}
	return out
}

func formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format(timeLayout)
}

func clampLimit(n int32) int {
	if n <= 0 {
		return defaultRunLimit
	}
	if int(n) > maxRunLimit {
		return maxRunLimit
	}
	return int(n)
}

func operatorOf(ctx context.Context) string {
	if name := authz.GetUsername(ctx); name != "" {
		return name
	}
	if id := authz.GetAccountId(ctx); id > 0 {
		return fmt.Sprintf("account:%d", id)
	}
	return "unknown"
}

func lenOf(v any) int {
	switch x := v.(type) {
	case []model.Pipeline:
		return len(x)
	case []model.Environment:
		return len(x)
	case []model.Run:
		return len(x)
	}
	return 0
}

func numberOf(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

// releaseError 把发布域错误翻译成 gRPC 状态码。
func releaseError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, release.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, release.ErrInvalidVersion), errors.Is(err, release.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, release.ErrEnvBusy), errors.Is(err, release.ErrStateConflict),
		errors.Is(err, release.ErrNoPrevious), errors.Is(err, release.ErrPipelineOffline):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		return status.Error(codes.NotFound, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}
