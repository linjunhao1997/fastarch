package model

import (
	"strings"
	"time"
)

const (
	RunStatusPending          = "pending"
	RunStatusRunning          = "running"
	RunStatusAwaitingApproval = "awaiting_approval"
	RunStatusSucceeded        = "succeeded"
	RunStatusFailed           = "failed"
	RunStatusRejected         = "rejected"

	StageQueued   = "queued"
	StageCheckout = "checkout"
	StageBuild    = "build"
	StagePush     = "push"
	StageApproval = "approval"
	StageDeploy   = "deploy"
	StageVerify   = "verify"
	StageRollback = "rollback"
	StageDone     = "done"

	StageStatusPending   = "pending"
	StageStatusRunning   = "running"
	StageStatusSucceeded = "succeeded"
	StageStatusFailed    = "failed"
	StageStatusSkipped   = "skipped"

	KindRelease  = "release"
	KindRollback = "rollback"

	EnvStatusReady     = "ready"
	EnvStatusDeploying = "deploying"
	EnvStatusDegraded  = "degraded"
	EnvStatusFailed    = "failed"
)

// Pipeline 是平台预置的交付流水线，不接受用户自定义脚本。
type Pipeline struct {
	ID                 int64     `gorm:"column:id;primaryKey" json:"id"`
	Code               string    `gorm:"column:code;size:64;uniqueIndex" json:"code"`
	Name               string    `gorm:"column:name;size:128" json:"name"`
	Image              string    `gorm:"column:image;size:255" json:"image"`
	BuildContext       string    `gorm:"column:build_context;size:255" json:"build_context"`
	ContainerPort      int       `gorm:"column:container_port" json:"container_port"`
	HealthPath         string    `gorm:"column:health_path;size:128" json:"health_path"`
	Description        string    `gorm:"column:description;type:text" json:"description"`
	Enabled            bool      `gorm:"column:enabled;default:true" json:"enabled"`
	RepoURL            string    `gorm:"column:repo_url;size:255" json:"repo_url"`
	BranchFilter       string    `gorm:"column:branch_filter;size:255" json:"branch_filter"`
	WebhookSecret      string    `gorm:"column:webhook_secret;size:255" json:"-"`
	VersionStrategy    string    `gorm:"column:version_strategy;size:32" json:"version_strategy"`
	WebhookEnvironment string    `gorm:"column:webhook_environment;size:64" json:"webhook_environment"`
	NotifyOnSuccess    bool      `gorm:"column:notify_on_success;default:false" json:"notify_on_success"`
	// Manifest 是服务清单路径（相对仓库根）；非空即 monorepo 模式，
	// cd 读清单发现服务、按本次变更只发布受影响的那些。
	Manifest          string    `gorm:"column:manifest;size:255" json:"manifest"`
	// Layout 是仓库形态，取值来自字典 repo_layout（monorepo / polyrepo）。
	// 空值表示老数据，按 Manifest 是否为空兼容推断。
	Layout string `gorm:"column:layout;size:32" json:"layout"`
	WebhookConfigured  bool      `gorm:"-" json:"webhook_configured"`
	CreateTime         time.Time `gorm:"column:create_time" json:"create_time"`
	UpdateTime         time.Time `gorm:"column:update_time" json:"update_time"`
}

func (Pipeline) TableName() string { return "t_pipeline" }

// 仓库形态取值，与字典 repo_layout 的 value 对应。
const (
	LayoutMonorepo = "monorepo" // 单仓多服务
	LayoutPolyrepo = "polyrepo" // 单仓单服务
)

// EffectiveLayout 返回流水线实际生效的仓库形态。
// layout 为空的是加字段之前的老数据，按 manifest 是否为空推断，语义与旧行为一致。
func (p Pipeline) EffectiveLayout() string {
	if v := strings.TrimSpace(p.Layout); v != "" {
		return v
	}
	if strings.TrimSpace(p.Manifest) != "" {
		return LayoutMonorepo
	}
	return LayoutPolyrepo
}

type Environment struct {
	ID                int64     `gorm:"column:id;primaryKey" json:"id"`
	Code              string    `gorm:"column:code;size:64;uniqueIndex" json:"code"`
	Name              string    `gorm:"column:name;size:128" json:"name"`
	Runtime           string    `gorm:"column:runtime;size:64" json:"runtime"`
	URL               string    `gorm:"column:url;size:255" json:"url"`
	Port              int       `gorm:"column:port" json:"port"`
	RequiresApproval  bool      `gorm:"column:requires_approval" json:"requires_approval"`
	CurrentReleaseID  int64     `gorm:"column:current_release_id" json:"current_release_id"`
	PreviousReleaseID int64     `gorm:"column:previous_release_id" json:"previous_release_id"`
	CurrentVersion    string    `gorm:"column:current_version;size:64" json:"current_version"`
	PreviousVersion   string    `gorm:"column:previous_version;size:64" json:"previous_version"`
	Status            string    `gorm:"column:status;size:32" json:"status"`
	CreateTime        time.Time `gorm:"column:create_time" json:"create_time"`
	UpdateTime        time.Time `gorm:"column:update_time" json:"update_time"`
}

func (Environment) TableName() string { return "t_environment" }

type Run struct {
	ID            int64      `gorm:"column:id;primaryKey" json:"id"`
	PipelineID    int64      `gorm:"column:pipeline_id;index" json:"pipeline_id"`
	EnvironmentID int64      `gorm:"column:environment_id;index" json:"environment_id"`
	TaskID        string     `gorm:"column:task_id;size:64" json:"task_id"`
	Kind          string     `gorm:"column:kind;size:16" json:"kind"`
	Version       string     `gorm:"column:version;size:64" json:"version"`
	Image         string     `gorm:"column:image;size:255" json:"image"`
	Status        string     `gorm:"column:status;size:32" json:"status"`
	Stage         string     `gorm:"column:stage;size:32" json:"stage"`
	Log           string     `gorm:"column:log;type:longtext" json:"log"`
	Error         string     `gorm:"column:error;type:text" json:"error"`
	Operator      string     `gorm:"column:operator;size:64" json:"operator"`
	SourceRef     string     `gorm:"column:source_ref;size:200" json:"source_ref"`
	CommitSHA     string     `gorm:"column:commit_sha;size:64" json:"commit_sha"`
	StartedAt     *time.Time `gorm:"column:started_at" json:"started_at"`
	FinishedAt    *time.Time `gorm:"column:finished_at" json:"finished_at"`
	// 通知投递结果快照：状态/渠道/消息中心记录 id/失败原因/落定时间。
	// 与 run 自身状态解耦——通知失败不改运行结果，只影响这一组列。
	NotifyStatus     string     `gorm:"column:notify_status;size:16" json:"notify_status"`
	NotifyChannel    string     `gorm:"column:notify_channel;size:64" json:"notify_channel"`
	NotifyRecordID   int64      `gorm:"column:notify_record_id" json:"notify_record_id"`
	NotifyError      string     `gorm:"column:notify_error;size:512" json:"notify_error"`
	NotifyRetryCount int32      `gorm:"column:notify_retry_count;default:0" json:"notify_retry_count"`
	NotifyTime       *time.Time `gorm:"column:notify_time" json:"notify_time"`
	CreateTime     time.Time  `gorm:"column:create_time" json:"create_time"`
	UpdateTime     time.Time  `gorm:"column:update_time" json:"update_time"`
}

func (Run) TableName() string { return "t_run" }

// RunStage 是运行的分阶段执行记录；删除策略: 随运行记录保留，不单独删除。
type RunStage struct {
	ID          int64      `gorm:"column:id;primaryKey" json:"id"`
	RunID       int64      `gorm:"column:run_id;index" json:"run_id"`
	Seq         int        `gorm:"column:seq" json:"seq"`
	Name        string     `gorm:"column:name;size:32" json:"name"`
	Status      string     `gorm:"column:status;size:32" json:"status"`
	Log         string     `gorm:"column:log;type:longtext" json:"log"`
	Error       string     `gorm:"column:error;type:text" json:"error"`
	OutputsJSON string     `gorm:"column:outputs_json;type:text" json:"outputs_json"`
	StartedAt   *time.Time `gorm:"column:started_at" json:"started_at"`
	FinishedAt  *time.Time `gorm:"column:finished_at" json:"finished_at"`
	CreateTime  time.Time  `gorm:"column:create_time" json:"create_time"`
	UpdateTime  time.Time  `gorm:"column:update_time" json:"update_time"`
}

func (RunStage) TableName() string { return "t_run_stage" }

// 运行产物：一次发布从头到尾留下的可核对凭据。
const (
	ArtifactKindCommit     = "commit"
	ArtifactKindImage      = "image"
	ArtifactKindDeployment = "deployment"
	ArtifactKindEndpoint   = "endpoint"
)

// Artifact 是一份产物台账记录（同一次运行内 kind+name 唯一，可被后续阶段回填）。
type Artifact struct {
	ID         int64     `gorm:"column:id;primaryKey" json:"id"`
	RunID      int64     `gorm:"column:run_id;index;uniqueIndex:uk_run_kind_name" json:"run_id"`
	Stage      string    `gorm:"column:stage;size:32" json:"stage"`
	Kind       string    `gorm:"column:kind;size:32;uniqueIndex:uk_run_kind_name" json:"kind"`
	Name       string    `gorm:"column:name;size:128;uniqueIndex:uk_run_kind_name" json:"name"`
	Ref        string    `gorm:"column:ref;size:512" json:"ref"`
	Digest     string    `gorm:"column:digest;size:160" json:"digest"`
	SizeBytes  int64     `gorm:"column:size_bytes" json:"size_bytes"`
	MetaJSON   string    `gorm:"column:meta_json;type:text" json:"meta_json"`
	CreateTime time.Time `gorm:"column:create_time" json:"create_time"`
	UpdateTime time.Time `gorm:"column:update_time" json:"update_time"`
}

func (Artifact) TableName() string { return "t_artifact" }

type Release struct {
	ID            int64     `gorm:"column:id;primaryKey" json:"id"`
	PipelineID    int64     `gorm:"column:pipeline_id;index" json:"pipeline_id"`
	EnvironmentID int64     `gorm:"column:environment_id;index" json:"environment_id"`
	RunID         int64     `gorm:"column:run_id;index" json:"run_id"`
	Version       string    `gorm:"column:version;size:64" json:"version"`
	Image         string    `gorm:"column:image;size:255" json:"image"`
	Status        string    `gorm:"column:status;size:32" json:"status"`
	CreateTime    time.Time `gorm:"column:create_time" json:"create_time"`
}

func (Release) TableName() string { return "t_release" }

type Approval struct {
	ID         int64      `gorm:"column:id;primaryKey" json:"id"`
	RunID      int64      `gorm:"column:run_id;index" json:"run_id"`
	Status     string     `gorm:"column:status;size:32" json:"status"`
	Comment    string     `gorm:"column:comment;type:text" json:"comment"`
	Approver   string     `gorm:"column:approver;size:64" json:"approver"`
	DecidedAt  *time.Time `gorm:"column:decided_at" json:"decided_at"`
	CreateTime time.Time  `gorm:"column:create_time" json:"create_time"`
}

func (Approval) TableName() string { return "t_approval" }

// WebhookEvent 是 Git 触发审计记录，不保存请求原文与密钥。
type WebhookEvent struct {
	ID          int64     `gorm:"column:id;primaryKey" json:"id"`
	PipelineID  int64     `gorm:"column:pipeline_id;index" json:"pipeline_id"`
	Provider    string    `gorm:"column:provider;size:32" json:"provider"`
	Event       string    `gorm:"column:event;size:32" json:"event"`
	Repo        string    `gorm:"column:repo;size:255" json:"repo"`
	Ref         string    `gorm:"column:ref;size:255" json:"ref"`
	Branch      string    `gorm:"column:branch;size:128" json:"branch"`
	Tag         string    `gorm:"column:tag;size:128" json:"tag"`
	CommitSHA   string    `gorm:"column:commit_sha;size:64" json:"commit_sha"`
	Version     string    `gorm:"column:version;size:64" json:"version"`
	RunID       int64     `gorm:"column:run_id" json:"run_id"`
	Status      string    `gorm:"column:status;size:32" json:"status"`
	Message     string    `gorm:"column:message;type:text" json:"message"`
	PayloadHash string    `gorm:"column:payload_hash;size:64" json:"payload_hash"`
	CreateTime  time.Time `gorm:"column:create_time;index" json:"create_time"`
}

func (WebhookEvent) TableName() string { return "t_webhook_event" }

// WorkloadSpec 是工作负载的「期望状态」：端口、副本数、资源等通用配置的唯一来源。
// 集群里的实际对象不落库，用 K8s API 回读后与这里的渲染结果对比。
type WorkloadSpec struct {
	ID              int64     `gorm:"column:id;primaryKey" json:"id"`
	Namespace       string    `gorm:"column:namespace;size:64" json:"namespace"`
	Name            string    `gorm:"column:name;size:128" json:"name"`
	Kind            string    `gorm:"column:kind;size:32" json:"kind"`
	AppCode         string    `gorm:"column:app_code;size:64" json:"app_code"`
	Image           string    `gorm:"column:image;size:255" json:"image"`
	Replicas        int32     `gorm:"column:replicas" json:"replicas"`
	ContainerPort   int32     `gorm:"column:container_port" json:"container_port"`
	ServicePort     int32     `gorm:"column:service_port" json:"service_port"`
	HealthPath      string    `gorm:"column:health_path;size:128" json:"health_path"`
	IngressHost     string    `gorm:"column:ingress_host;size:255" json:"ingress_host"`
	ImagePullSecret string    `gorm:"column:image_pull_secret;size:64" json:"image_pull_secret"`
	EnvJSON         string    `gorm:"column:env_json;type:text" json:"env_json"`
	ResourcesJSON   string    `gorm:"column:resources_json;type:text" json:"resources_json"`
	LabelsJSON      string    `gorm:"column:labels_json;type:text" json:"labels_json"`
	Source          string    `gorm:"column:source;size:32" json:"source"`
	CreateTime      time.Time `gorm:"column:create_time" json:"create_time"`
	UpdateTime      time.Time `gorm:"column:update_time" json:"update_time"`
}

func (WorkloadSpec) TableName() string { return "t_workload_spec" }

// 工作负载期望状态的来源：平台自身（只登记）或流水线（cd 负责发布）。
const (
	WorkloadSourcePlatform = "platform"
	WorkloadSourcePipeline = "pipeline"
)
