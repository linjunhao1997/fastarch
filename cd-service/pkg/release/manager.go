package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"cd-service/conf"
	"cd-service/pkg/model"
	"cd-service/pkg/notify"
	"cd-service/pkg/runner"
	"cd-service/pkg/source"
)

var (
	ErrNotFound        = errors.New("资源不存在")
	ErrEnvBusy         = errors.New("环境有发布会话进行中")
	ErrInvalidVersion  = errors.New("版本号不合法：仅允许字母、数字、点、下划线和短横线，1~32 位")
	ErrNoPrevious      = errors.New("环境没有可回滚的上一版本")
	ErrStateConflict   = errors.New("当前状态不允许该操作")
	ErrPipelineOffline = errors.New("流水线不存在或已停用")
	ErrInvalidInput    = errors.New("参数不合法")
)

var (
	versionRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	codeRe    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	commitRe  = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
)

// Notifier 是发布结果的外部通知出口（消息中心 / 飞书群机器人）。
// 实现必须自带超时；发送失败只记日志，不得影响发布状态。
type Notifier = notify.Notifier

// Manager 是发布控制面的深模块：对外只暴露动作，状态机、互斥、失败恢复都在内部。
type Manager struct {
	db      *gorm.DB
	runner  runner.Runner
	cfg     *conf.Config
	fetcher source.Fetcher
	notify  Notifier

	mu    sync.Mutex
	locks map[string]*sync.Mutex

	stageIDs     map[int64]int64
	stageOffsets map[int64]int
}

type RunDetail struct {
	Run         model.Run         `json:"run"`
	Pipeline    model.Pipeline    `json:"pipeline"`
	Environment model.Environment `json:"environment"`
	Approval    *model.Approval   `json:"approval,omitempty"`
	Stages      []model.RunStage  `json:"stages"`
	Artifacts   []model.Artifact  `json:"artifacts"`
}

func NewManager(db *gorm.DB, r runner.Runner, cfg *conf.Config) *Manager {
	m := NewManagerQuiet(db, r, cfg)
	m.recoverInterrupted()
	return m
}

// NewManagerQuiet 只装配依赖，不做启动恢复；供仅承接 Webhook 的网关进程使用，
// 避免把 gRPC 进程正在执行的发布误标为 interrupted。
func NewManagerQuiet(db *gorm.DB, r runner.Runner, cfg *conf.Config) *Manager {
	m := &Manager{
		db: db, runner: r, cfg: cfg, locks: map[string]*sync.Mutex{},
		fetcher:      source.NewGitFetcher(cfg.Server.WorkDir, cfg.Source.GitBin, cfg.Source.Depth, cfg.Source.Token, cfg.Source.CloneBase),
		stageIDs:     map[int64]int64{},
		stageOffsets: map[int64]int{},
	}
	// 通知出口：配了消息中心就走 sender（发送记录可查），否则退回直连飞书机器人。
	switch {
	case cfg.Control.Notify.UseSender():
		m.notify = notify.NewSender(
			cfg.Control.Notify.SenderAddr, cfg.Control.Notify.IAMAuthURL,
			cfg.Control.Notify.AccessKey, cfg.Control.Notify.SecretKey,
			cfg.Control.Notify.Channel, cfg.Control.Notify.Namespace,
		)
	case cfg.Control.Notify.Enabled():
		m.notify = notify.NewFeishu(cfg.Control.Notify.Webhook, cfg.Control.Notify.Secret)
	}
	return m
}

// CloneBase 返回服务端 clone 用的仓库基地址，供仓库列表把回环地址改写掉。
func (m *Manager) CloneBase() string {
	if m.cfg == nil {
		return ""
	}
	return m.cfg.Source.CloneBase
}

func (m *Manager) envLock(code string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.locks[code]
	if !ok {
		l = &sync.Mutex{}
		m.locks[code] = l
	}
	return l
}

// tryLockWithin 在 wait 时间内反复尝试拿锁，拿不到返回 false（调用方据此回「环境正忙」）。
func tryLockWithin(l *sync.Mutex, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		if l.TryLock() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (m *Manager) recoverInterrupted() {
	now := time.Now()
	m.failInterruptedStages(now)
	res := m.db.Model(&model.Run{}).
		Where("status IN ?", []string{model.RunStatusPending, model.RunStatusRunning, model.RunStatusAwaitingApproval}).
		Updates(map[string]any{
			"status":      model.RunStatusFailed,
			"stage":       model.StageDone,
			"error":       "interrupted by platform restart",
			"finished_at": now,
			"update_time": now,
		})
	if res.Error != nil {
		log.Printf("WARN recover interrupted runs: %v", res.Error)
	} else if res.RowsAffected > 0 {
		log.Printf("INFO recovered interrupted runs count=%d", res.RowsAffected)
	}
	m.db.Model(&model.Approval{}).Where("status = ?", "pending").
		Updates(map[string]any{"status": "rejected", "comment": "platform restart", "decided_at": now})
	m.db.Model(&model.Environment{}).Where("status = ?", model.EnvStatusDeploying).
		Updates(map[string]any{"status": model.EnvStatusReady, "update_time": now})
}

func (m *Manager) Pipelines() ([]model.Pipeline, error) {
	var out []model.Pipeline
	if err := m.db.Order("id ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	for i := range out {
		out[i].WebhookConfigured = out[i].WebhookSecret != ""
	}
	return out, nil
}

// PipelineByCode 按 code 查流水线，Webhook 验签需要读取密钥；不要求 enabled。
func (m *Manager) PipelineByCode(code string) (*model.Pipeline, error) {
	var p model.Pipeline
	if err := m.db.Where("code = ?", code).First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.WebhookConfigured = p.WebhookSecret != ""
	return &p, nil
}

func (m *Manager) WebhookEvents(limit int) ([]model.WebhookEvent, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var out []model.WebhookEvent
	err := m.db.Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (m *Manager) RecordWebhookEvent(e *model.WebhookEvent) error {
	if e.CreateTime.IsZero() {
		e.CreateTime = time.Now()
	}
	return m.db.Create(e).Error
}

func (m *Manager) Environments() ([]model.Environment, error) {
	var out []model.Environment
	err := m.db.Order("id ASC").Find(&out).Error
	return out, err
}

func (m *Manager) Runs(limit int) ([]model.Run, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	var out []model.Run
	err := m.db.Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (m *Manager) Overview() (map[string]any, error) {
	pipelines, err := m.Pipelines()
	if err != nil {
		return nil, err
	}
	envs, err := m.Environments()
	if err != nil {
		return nil, err
	}
	runs, err := m.Runs(10)
	if err != nil {
		return nil, err
	}
	var pending int64
	if err := m.db.Model(&model.Approval{}).Where("status = ?", "pending").Count(&pending).Error; err != nil {
		return nil, err
	}
	return map[string]any{
		"pipelines":         pipelines,
		"environments":      envs,
		"runs":              runs,
		"pending_approvals": pending,
		"generated_at":      time.Now(),
	}, nil
}

func (m *Manager) RunDetail(id int64) (*RunDetail, error) {
	var r model.Run
	if err := m.db.First(&r, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var p model.Pipeline
	if err := m.db.First(&p, r.PipelineID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var e model.Environment
	if err := m.db.First(&e, r.EnvironmentID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var a model.Approval
	detail := &RunDetail{Run: r, Pipeline: p, Environment: e}
	var stages []model.RunStage
	if err := m.db.Where("run_id = ?", r.ID).Order("seq, id").Find(&stages).Error; err == nil {
		detail.Stages = stages
	}
	var artifacts []model.Artifact
	if err := m.db.Where("run_id = ?", r.ID).Order("id").Find(&artifacts).Error; err == nil {
		detail.Artifacts = artifacts
	}
	if err := m.db.Where("run_id = ?", r.ID).Order("id DESC").First(&a).Error; err == nil {
		detail.Approval = &a
	}
	return detail, nil
}

func (m *Manager) CreateRun(pipelineCode, envCode, version, operator string, taskID ...string) (*model.Run, error) {
	return m.createRun(pipelineCode, envCode, version, operator, "", "", taskID...)
}

// CreateRunFrom 用于 Webhook 触发：带上事件里的分支/标签与精确提交，构建可复现。
func (m *Manager) CreateRunFrom(pipelineCode, envCode, version, operator, ref, commitSHA string, taskID ...string) (*model.Run, error) {
	return m.createRun(pipelineCode, envCode, version, operator, ref, commitSHA, taskID...)
}

func (m *Manager) createRun(pipelineCode, envCode, version, operator, ref, commitSHA string, taskID ...string) (*model.Run, error) {
	version = strings.TrimSpace(version)
	if !versionRe.MatchString(version) {
		return nil, ErrInvalidVersion
	}
	task := ""
	if len(taskID) > 0 {
		task = strings.TrimSpace(taskID[0])
	}
	commitSHA = strings.TrimSpace(commitSHA)
	if commitSHA != "" && !commitRe.MatchString(commitSHA) {
		return nil, fmt.Errorf("commit SHA 不合法: %w", ErrInvalidInput)
	}
	var p model.Pipeline
	if err := m.db.Where("code = ? AND enabled = ?", pipelineCode, true).First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrPipelineOffline
		}
		return nil, err
	}
	if strings.TrimSpace(p.RepoURL) == "" {
		return nil, fmt.Errorf("流水线 %s 未配置仓库地址: %w", p.Code, ErrInvalidInput)
	}
	var e model.Environment
	if err := m.db.Where("code = ?", envCode).First(&e).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !codeRe.MatchString(p.Code) || !codeRe.MatchString(e.Code) {
		return nil, fmt.Errorf("流水线或环境 code 含非法字符: %w", ErrInvalidInput)
	}
	if m.hasActiveRun(e.ID) {
		return nil, ErrEnvBusy
	}
	l := m.envLock(e.Code)
	if !l.TryLock() {
		return nil, ErrEnvBusy
	}
	if m.hasActiveRun(e.ID) {
		l.Unlock()
		return nil, ErrEnvBusy
	}

	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = defaultRef(p.BranchFilter)
	}
	now := time.Now()
	r := model.Run{
		PipelineID: p.ID, EnvironmentID: e.ID, TaskID: task, Kind: model.KindRelease,
		Version: version, Image: m.imageRef(p, version),
		Status: model.RunStatusPending, Stage: model.StageQueued,
		Operator: operator, SourceRef: ref, CommitSHA: commitSHA,
		CreateTime: now, UpdateTime: now,
	}
	if err := m.db.Create(&r).Error; err != nil {
		l.Unlock()
		return nil, err
	}
	go m.executeRelease(r.ID, p, e, version, r.Image, ref, commitSHA, l)
	return &r, nil
}

// defaultRef 只在分支过滤是单一精确分支时用于手工构建；通配/多分支交给远端默认分支。
func defaultRef(filter string) string {
	filter = strings.TrimSpace(filter)
	if filter == "" || strings.ContainsAny(filter, "*,") || strings.ContainsAny(filter, " \t") {
		return ""
	}
	if strings.HasPrefix(filter, "-") || strings.Contains(filter, "..") {
		return ""
	}
	return filter
}

func (m *Manager) hasActiveRun(envID int64) bool {
	var count int64
	m.db.Model(&model.Run{}).
		Where("environment_id = ?", envID).
		Where("status IN ?", []string{model.RunStatusPending, model.RunStatusRunning, model.RunStatusAwaitingApproval}).
		Count(&count)
	return count > 0
}

func (m *Manager) executeRelease(runID int64, p model.Pipeline, e model.Environment, version, image, ref, commitSHA string, l *sync.Mutex) {
	defer l.Unlock()
	now := time.Now()
	m.patchRun(runID, map[string]any{
		"status": model.RunStatusRunning, "stage": model.StageCheckout,
		"started_at": now, "update_time": now,
	})
	m.setEnvStatus(e.ID, model.EnvStatusDeploying)

	logs := &strings.Builder{}
	timeout := time.Duration(m.cfg.Runtime.CommandTimeoutSeconds) * time.Second

	// 阶段 1：获取源码。提交 SHA 既写进运行记录，也进产物台账，后面每一步都能对回同一份代码。
	m.beginStage(runID, model.StageCheckout, logs)
	fetchCtx, fetchCancel := context.WithTimeout(context.Background(), timeout)
	fetched, err := m.fetcher.Fetch(fetchCtx, source.Spec{
		RepoURL: p.RepoURL, Ref: ref, CommitSHA: commitSHA,
		Pipeline: p.Code, RunID: runID,
	})
	fetchCancel()
	appendLog(logs, fetched.Log)
	if err != nil {
		m.failRun(runID, model.StageCheckout, logs.String(), fmt.Errorf("获取源码失败：%w", err), e, false)
		return
	}
	defer func() { _ = m.fetcher.Cleanup(fetched.Dir) }()
	if fetched.CommitSHA != "" {
		m.patchRun(runID, map[string]any{"commit_sha": fetched.CommitSHA, "update_time": time.Now()})
	}
	// 源码产物：name 是分支，ref 是确定的 commit SHA（可复制、可追溯），仓库地址放 meta。
	m.upsertArtifact(runID, model.StageCheckout, model.ArtifactKindCommit, ref,
		fetched.CommitSHA, "", 0,
		map[string]any{"repo": p.RepoURL, "ref": ref, "pipeline": p.Code})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"repo": p.RepoURL, "ref": ref, "commit": fetched.CommitSHA,
	})

	// 单仓多服务（monorepo）：改由 executeMono 逐服务构建发布，
	// 版本/镜像 tag/服务目录都在那里按本次提交推导，不在流水线配置里写死。
	if p.EffectiveLayout() == model.LayoutMonorepo {
		m.executeMono(runID, p, e, fetched.Dir, version, ref, logs)
		return
	}

	// 阶段 2：构建镜像。构建上下文固定是仓库根（服务用 replace 引用了 ../idl、
	// ../contrib，只给服务目录会编译失败），Dockerfile 由 build_context 指向的服务目录决定。
	m.beginStage(runID, model.StageBuild, logs)
	serviceDir := filepath.Join(fetched.Dir, filepath.Clean(p.BuildContext))
	if err := checkBuildContext(serviceDir); err != nil {
		m.failRun(runID, model.StageBuild, logs.String(), err, e, false)
		return
	}
	dockerfile := filepath.ToSlash(filepath.Join(filepath.Clean(p.BuildContext), "Dockerfile"))
	buildCtx, buildCancel := context.WithTimeout(context.Background(), timeout)
	defer buildCancel()
	buildLog, err := m.runner.Build(buildCtx, runner.BuildSpec{
		Image: image, ContextDir: fetched.Dir, Dockerfile: dockerfile, Version: version,
	})
	appendLog(logs, buildLog)
	if err != nil {
		m.failRun(runID, model.StageBuild, logs.String(), err, e, false)
		return
	}
	m.upsertArtifact(runID, model.StageBuild, model.ArtifactKindImage, "image", image, "", 0,
		map[string]any{"pipeline": p.Code, "version": version, "context": p.BuildContext})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"image": image, "version": version, "build_context": p.BuildContext, "dockerfile": dockerfile,
	})

	// 阶段 3：推送镜像。配了仓库才推，没配也要留一条 skipped 阶段，时间线才完整。
	if !m.pushImage(runID, p, e, image, logs) {
		return
	}
	m.saveLog(runID, logs.String())

	if e.RequiresApproval {
		m.db.Create(&model.Approval{RunID: runID, Status: "pending", CreateTime: time.Now()})
		m.patchRun(runID, map[string]any{
			"status": model.RunStatusAwaitingApproval, "stage": model.StageApproval,
			"update_time": time.Now(),
		})
		m.beginStage(runID, model.StageApproval, logs)
		m.setEnvStatus(e.ID, model.EnvStatusReady)
		return
	}

	m.deployAndVerify(runID, p, e, version, image, logs)
}

func (m *Manager) deployAndVerify(runID int64, p model.Pipeline, e model.Environment, version, image string, logs *strings.Builder) {
	m.patchRun(runID, map[string]any{"status": model.RunStatusRunning, "update_time": time.Now()})
	m.beginStage(runID, model.StageDeploy, logs)
	m.setEnvStatus(e.ID, model.EnvStatusDeploying)

	timeout := time.Duration(m.cfg.Runtime.CommandTimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	m.recordWorkloadSpec(p, e, image)
	deploySpec := m.deploySpec(p, e, version, image)
	deployLog, err := m.runner.Deploy(ctx, deploySpec)
	cancel()
	appendLog(logs, deployLog)
	if err != nil {
		m.failRun(runID, model.StageDeploy, logs.String(), err, e, true)
		return
	}
	m.upsertArtifact(runID, model.StageDeploy, model.ArtifactKindDeployment, deploySpec.ContainerName,
		deploySpec.Namespace+"/"+deploySpec.ContainerName, "", 0, map[string]any{
			"namespace": deploySpec.Namespace, "workload": deploySpec.ContainerName,
			"image": image, "replicas": deploySpec.Replicas, "ingress_host": deploySpec.IngressHost,
		})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"namespace": deploySpec.Namespace, "workload": deploySpec.ContainerName,
		"image": image, "replicas": deploySpec.Replicas, "ingress_host": deploySpec.IngressHost,
	})

	m.beginStage(runID, model.StageVerify, logs)
	if !m.verifyStage(runID, p, e, version, image, logs) {
		return
	}
	m.completeRun(runID, p, e, version, image, logs.String())
}

// verifyStage 执行健康检查阶段；返回 false 表示已失败（failRun 已写状态）。
// 抽出来让「从健康检查重试」只重跑检查，不把已经部署好的工作负载再重建一次。
func (m *Manager) verifyStage(runID int64, p model.Pipeline, e model.Environment, version, image string, logs *strings.Builder) bool {
	verify := m.verifySpec(p, e)
	err := m.runner.Verify(context.Background(), verify)
	appendLog(logs, fmt.Sprintf("[verify] GET %s\n", verify.URL))
	m.upsertArtifact(runID, model.StageVerify, model.ArtifactKindEndpoint, "health",
		verify.URL, "", 0, map[string]any{"ok": err == nil, "error": errText(err)})
	if err != nil {
		deploySpec := m.deploySpec(p, e, version, image)
		err = m.withWorkloadDiagnosis(err, deploySpec.Namespace, deploySpec.ContainerName, logs)
		m.failRun(runID, model.StageVerify, logs.String(), err, e, true)
		return false
	}
	appendLog(logs, fmt.Sprintf("[verify] 健康检查通过：%s\n", verify.URL))
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"url": verify.URL, "ok": true,
	})
	return true
}

// errText 把错误压成产物里的一行说明，nil 时为空串。
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// pushImage 执行推送阶段并落产物；返回 false 表示已失败（failRun 已写状态）。
// 抽出来是为了让「从推送阶段重试」复用同一段逻辑，而不是照抄一份。
func (m *Manager) pushImage(runID int64, p model.Pipeline, e model.Environment, image string, logs *strings.Builder) bool {
	m.beginStage(runID, model.StagePush, logs)
	reg := m.cfg.Control.Registry
	if !reg.Enabled() {
		appendLog(logs, "[push] 未配置 control.registry.url，跳过推送\n")
		m.endStageWithOutputs(runID, model.StageStatusSkipped, "", logs.String(), map[string]any{
			"skipped": true, "reason": "control.registry.url 未配置",
		})
		return true
	}
	pusher, ok := m.runner.(runner.Pusher)
	if !ok {
		m.failRun(runID, model.StagePush, logs.String(),
			fmt.Errorf("当前运行时（runtime.cli=%s）不支持推送镜像，但已配置 control.registry.url", m.cfg.Runtime.CLI), e, false)
		return false
	}
	timeout := time.Duration(m.cfg.Runtime.CommandTimeoutSeconds) * time.Second
	pushCtx, pushCancel := context.WithTimeout(context.Background(), timeout)
	pushLog, err := pusher.Push(pushCtx, runner.PushSpec{
		Image: image, Username: reg.Username, Password: reg.Password,
	})
	pushCancel()
	appendLog(logs, pushLog)
	if err != nil {
		m.failRun(runID, model.StagePush, logs.String(), fmt.Errorf("推送镜像失败：%w", err), e, false)
		return false
	}
	digest, size := m.imageDigestWithTimeout(image)
	m.upsertArtifact(runID, model.StagePush, model.ArtifactKindImage, "image", image, digest, size,
		map[string]any{"registry": reg.URL, "project": reg.Project})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"image": image, "digest": digest, "size_bytes": size,
	})
	return true
}

// RetryRun 从失败阶段续跑一次运行：只重跑失败阶段及其后续，已完成阶段的日志与产物保留。
// checkout/build 依赖的中间产物（临时源码目录、本地构建结果）在失败后不能假定还在，只能从获取源码重来。
func (m *Manager) RetryRun(runID int64, operator string) (*model.Run, error) {
	var run model.Run
	if err := m.db.First(&run, runID).Error; err != nil {
		return nil, ErrNotFound
	}
	if run.Status != model.RunStatusFailed {
		return nil, fmt.Errorf("%w：只有失败的运行可以重试（当前 %s）", ErrStateConflict, run.Status)
	}
	if m.hasActiveRun(run.EnvironmentID) {
		return nil, ErrEnvBusy
	}
	var stages []model.RunStage
	if err := m.db.Where("run_id = ?", runID).Order("seq ASC").Find(&stages).Error; err != nil {
		return nil, err
	}
	var failed *model.RunStage
	for i := range stages {
		if stages[i].Status == model.StageStatusFailed {
			failed = &stages[i]
			break
		}
	}
	if failed == nil {
		return nil, fmt.Errorf("%w：找不到失败阶段，无法确定重试点", ErrStateConflict)
	}
	var p model.Pipeline
	if err := m.db.First(&p, run.PipelineID).Error; err != nil {
		return nil, ErrNotFound
	}
	var e model.Environment
	if err := m.db.First(&e, run.EnvironmentID).Error; err != nil {
		return nil, ErrNotFound
	}
	l := m.envLock(e.Code)
	// 失败状态是先落库、锁在 goroutine 收尾时才释放，用户可能刚好在这一瞬点重试；
	// 给锁一个短暂宽限，避免把「刚失败」误判成「环境正忙」。
	if !tryLockWithin(l, 500*time.Millisecond) {
		return nil, ErrEnvBusy
	}
	now := time.Now()

	if failed.Name == model.StageCheckout || failed.Name == model.StageBuild {
		// 从头重来：清掉阶段与产物，避免时间线出现两轮同名阶段。
		m.db.Where("run_id = ?", runID).Delete(&model.RunStage{})
		m.db.Where("run_id = ?", runID).Delete(&model.Artifact{})
		m.saveLog(runID, fmt.Sprintf("[retry] %s 阶段失败后重试（操作人 %s）：中间产物已回收，从获取源码重新开始\n",
			failed.Name, operator))
		m.patchRun(runID, map[string]any{
			"status": model.RunStatusPending, "stage": model.StageCheckout,
			"error": "", "finished_at": nil, "update_time": now,
		})
		go m.executeRelease(runID, p, e, run.Version, run.Image, run.SourceRef, run.CommitSHA, l)
		return m.reloadRun(runID)
	}

	// push/deploy/verify 失败：保留前面已完成阶段，重跑失败阶段及其后续。
	logs := &strings.Builder{}
	logs.WriteString(m.logOf(runID))
	appendLog(logs, fmt.Sprintf("[retry] 从 %s 阶段重试（操作人 %s）\n", failed.Name, operator))
	m.db.Where("run_id = ? AND seq >= ?", runID, failed.Seq).Delete(&model.RunStage{})
	m.patchRun(runID, map[string]any{
		"status": model.RunStatusRunning, "stage": failed.Name,
		"error": "", "finished_at": nil, "update_time": now,
	})
	go m.resumeRelease(runID, p, e, run.Version, run.Image, failed.Name, logs, l)
	return m.reloadRun(runID)
}

// resumeRelease 按重试点续跑：push 之后继续部署校验，deploy 重跑部署，verify 只重做健康检查。
func (m *Manager) resumeRelease(runID int64, p model.Pipeline, e model.Environment, version, image, fromStage string, logs *strings.Builder, l *sync.Mutex) {
	defer l.Unlock()
	m.patchRun(runID, map[string]any{"status": model.RunStatusRunning, "update_time": time.Now()})
	m.setEnvStatus(e.ID, model.EnvStatusDeploying)

	switch fromStage {
	case model.StagePush:
		if !m.pushImage(runID, p, e, image, logs) {
			return
		}
	case model.StageApproval:
		// 审批已在这条运行里通过过，重试不再二次审批。
	case model.StageDeploy:
	case model.StageVerify:
		// 部署本身是成功的，只把健康检查再跑一遍，避免把已就绪的工作负载重建。
		if !m.verifyStage(runID, p, e, version, image, logs) {
			return
		}
		m.completeRun(runID, p, e, version, image, logs.String())
		return
	default:
		m.failRun(runID, fromStage, logs.String(), fmt.Errorf("不支持从阶段 %s 重试", fromStage), e, false)
		return
	}
	m.deployAndVerify(runID, p, e, version, image, logs)
}

// reloadRun 读回最新运行记录，供重试接口立即返回新状态。
func (m *Manager) reloadRun(runID int64) (*model.Run, error) {
	var run model.Run
	if err := m.db.First(&run, runID).Error; err != nil {
		return nil, ErrNotFound
	}
	return &run, nil
}

// WorkloadDiagnoser 是运行时可选的诊断能力：健康检查失败后回查工作负载，
// 把「connection refused」还原成 Pod 侧的真实原因。
type WorkloadDiagnoser interface {
	Diagnose(ctx context.Context, namespace, name string) (string, error)
}

// withWorkloadDiagnosis 在错误上补充 Pod 状态，并写进发布日志；诊断本身失败
// 不影响原始错误。
func (m *Manager) withWorkloadDiagnosis(err error, namespace, name string, logs *strings.Builder) error {
	if err == nil {
		return nil
	}
	d, ok := m.runner.(WorkloadDiagnoser)
	if !ok {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	detail, derr := d.Diagnose(ctx, namespace, name)
	if derr != nil || strings.TrimSpace(detail) == "" {
		return err
	}
	appendLog(logs, fmt.Sprintf("[verify] 工作负载诊断：%s\n", detail))
	// 摘要进错误信息（界面一行能看完），Pod 日志尾部只进发布日志。
	summary := strings.TrimSpace(strings.SplitN(detail, "\n", 2)[0])
	if r := []rune(summary); len(r) > 300 {
		summary = string(r[:300]) + "…"
	}
	return fmt.Errorf("%w；工作负载诊断：%s", err, summary)
}

func (m *Manager) Approve(runID int64, approver, comment string) error {
	var r model.Run
	if err := m.db.First(&r, runID).Error; err != nil {
		return ErrNotFound
	}
	if r.Status != model.RunStatusAwaitingApproval {
		return ErrStateConflict
	}
	var p model.Pipeline
	var e model.Environment
	if err := m.db.First(&p, r.PipelineID).Error; err != nil {
		return err
	}
	if err := m.db.First(&e, r.EnvironmentID).Error; err != nil {
		return err
	}
	now := time.Now()
	err := m.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Approval{}).Where("run_id = ? AND status = ?", runID, "pending").
			Updates(map[string]any{"status": "approved", "approver": approver, "comment": comment, "decided_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrStateConflict
		}
		return tx.Model(&model.Run{}).Where("id = ? AND status = ?", runID, model.RunStatusAwaitingApproval).
			Updates(map[string]any{"status": model.RunStatusRunning, "stage": model.StageDeploy, "update_time": now}).Error
	})
	if err != nil {
		return err
	}
	m.endStage(runID, model.StageStatusSucceeded, "", m.logOf(runID))
	l := m.envLock(e.Code)
	// executeRelease 在把 run 置为 awaiting_approval 后还要收尾并释放锁。
	// 这里等待锁而不是 TryLock，避免审批恰好落在收尾窗口内被误判为环境忙。
	l.Lock()
	go func() {
		// 宪法 XIV.4：goroutine 必须 defer recover——部署链路含 Docker/K8s/HTTP 复杂调用，
		// panic 不得击穿服务进程；按部署失败处理并允许自动回退上一版本。
		defer func() {
			if rec := recover(); rec != nil {
				m.failRun(runID, model.StageDeploy, m.logOf(runID), fmt.Errorf("deploy panic: %v", rec), e, true)
			}
		}()
		defer l.Unlock()
		logs := &strings.Builder{}
		appendLog(logs, m.logOf(runID))
		m.deployAndVerify(runID, p, e, r.Version, r.Image, logs)
	}()
	return nil
}

func (m *Manager) Reject(runID int64, approver, comment string) error {
	var r model.Run
	if err := m.db.First(&r, runID).Error; err != nil {
		return ErrNotFound
	}
	if r.Status != model.RunStatusAwaitingApproval {
		return ErrStateConflict
	}
	now := time.Now()
	err := m.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Approval{}).Where("run_id = ? AND status = ?", runID, "pending").
			Updates(map[string]any{"status": "rejected", "approver": approver, "comment": comment, "decided_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrStateConflict
		}
		msg := "审批拒绝"
		if strings.TrimSpace(comment) != "" {
			msg += "：" + strings.TrimSpace(comment)
		}
		return tx.Model(&model.Run{}).Where("id = ?", runID).Updates(map[string]any{
			"status": model.RunStatusRejected, "stage": model.StageDone, "error": msg,
			"finished_at": now, "update_time": now,
		}).Error
	})
	if err != nil {
		return err
	}
	msg := "审批拒绝"
	if strings.TrimSpace(comment) != "" {
		msg += "：" + strings.TrimSpace(comment)
	}
	m.endStage(runID, model.StageStatusFailed, msg, m.logOf(runID))
	return nil
}

func (m *Manager) Rollback(envCode, operator string) (*model.Run, error) {
	var e model.Environment
	if err := m.db.Where("code = ?", envCode).First(&e).Error; err != nil {
		return nil, ErrNotFound
	}
	if e.PreviousReleaseID <= 0 {
		return nil, ErrNoPrevious
	}
	if m.hasActiveRun(e.ID) {
		return nil, ErrEnvBusy
	}
	l := m.envLock(e.Code)
	if !l.TryLock() {
		return nil, ErrEnvBusy
	}
	var prev model.Release
	if err := m.db.First(&prev, e.PreviousReleaseID).Error; err != nil {
		l.Unlock()
		return nil, ErrNoPrevious
	}
	var p model.Pipeline
	if err := m.db.First(&p, prev.PipelineID).Error; err != nil {
		l.Unlock()
		return nil, err
	}
	now := time.Now()
	r := model.Run{
		PipelineID: p.ID, EnvironmentID: e.ID, Kind: model.KindRollback,
		Version: prev.Version, Image: prev.Image,
		Status: model.RunStatusRunning, Stage: model.StageRollback,
		Operator: operator, StartedAt: &now, CreateTime: now, UpdateTime: now,
	}
	if err := m.db.Create(&r).Error; err != nil {
		l.Unlock()
		return nil, err
	}
	go m.executeRollback(r.ID, p, e, prev, l)
	return &r, nil
}

func (m *Manager) executeRollback(runID int64, p model.Pipeline, e model.Environment, prev model.Release, l *sync.Mutex) {
	defer l.Unlock()
	logs := &strings.Builder{}
	m.beginStage(runID, model.StageRollback, logs)
	m.setEnvStatus(e.ID, model.EnvStatusDeploying)

	timeout := time.Duration(m.cfg.Runtime.CommandTimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	rollbackSpec := m.deploySpec(p, e, prev.Version, prev.Image)
	deployLog, err := m.runner.Deploy(ctx, rollbackSpec)
	cancel()
	appendLog(logs, deployLog)
	if err != nil {
		m.failRun(runID, model.StageRollback, logs.String(), err, e, false)
		return
	}
	m.endStage(runID, model.StageStatusSucceeded, "", logs.String())
	m.beginStage(runID, model.StageVerify, logs)
	verify := m.verifySpec(p, e)
	err = m.runner.Verify(context.Background(), verify)
	appendLog(logs, fmt.Sprintf("[verify] GET %s\n", verify.URL))
	if err != nil {
		err = m.withWorkloadDiagnosis(err, rollbackSpec.Namespace, rollbackSpec.ContainerName, logs)
		m.failRun(runID, model.StageVerify, logs.String(), err, e, false)
		return
	}
	appendLog(logs, fmt.Sprintf("[verify] 健康检查通过：%s\n", verify.URL))
	m.endStage(runID, model.StageStatusSucceeded, "", logs.String())

	now := time.Now()
	err = m.db.Transaction(func(tx *gorm.DB) error {
		rel := model.Release{
			PipelineID: p.ID, EnvironmentID: e.ID, RunID: runID,
			Version: prev.Version, Image: prev.Image, Status: "deployed", CreateTime: now,
		}
		if err := tx.Create(&rel).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.Environment{}).Where("id = ?", e.ID).Updates(map[string]any{
			"previous_release_id": e.CurrentReleaseID,
			"current_release_id":  rel.ID,
			"previous_version":    e.CurrentVersion,
			"current_version":     prev.Version,
			"status":              model.EnvStatusReady,
			"update_time":         now,
		}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Run{}).Where("id = ?", runID).Updates(map[string]any{
			"status": model.RunStatusSucceeded, "stage": model.StageDone, "log": capLog(logs.String()),
			"finished_at": now, "update_time": now,
		}).Error
	})
	if err != nil {
		m.failRun(runID, model.StageVerify, logs.String(), err, e, false)
	}
}

func (m *Manager) completeRun(runID int64, p model.Pipeline, e model.Environment, version, image, logs string) {
	now := time.Now()
	err := m.db.Transaction(func(tx *gorm.DB) error {
		rel := model.Release{
			PipelineID: p.ID, EnvironmentID: e.ID, RunID: runID,
			Version: version, Image: image,
			Status: "deployed", CreateTime: now,
		}
		if err := tx.Create(&rel).Error; err != nil {
			return err
		}
		if e.CurrentReleaseID > 0 {
			if err := tx.Model(&model.Release{}).Where("id = ?", e.CurrentReleaseID).
				Update("status", "superseded").Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.Environment{}).Where("id = ?", e.ID).Updates(map[string]any{
			"previous_release_id": e.CurrentReleaseID,
			"current_release_id":  rel.ID,
			"previous_version":    e.CurrentVersion,
			"current_version":     version,
			"status":              model.EnvStatusReady,
			"update_time":         now,
		}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Run{}).Where("id = ?", runID).Updates(map[string]any{
			"status": model.RunStatusSucceeded, "stage": model.StageDone, "log": capLog(logs),
			"finished_at": now, "update_time": now,
		}).Error
	})
	if err != nil {
		m.failRun(runID, model.StageVerify, logs, err, e, false)
		return
	}
	// 成功通知两档：流水线自己开了 notify_on_success 就发；
	// 否则看全局 control.notify.on_success（空=只报失败）。
	if p.NotifyOnSuccess || m.cfg.Control.Notify.SuccessScoped(e.Code) {
		m.notifySuccess(runID, p, e, version)
	}
}

// notifySuccess 推一条「发布成功」卡片；只在开关命中时发。
func (m *Manager) notifySuccess(runID int64, p model.Pipeline, e model.Environment, version string) {
	if m.notify == nil {
		return
	}
	var r model.Run
	if err := m.db.First(&r, runID).Error; err != nil {
		return
	}
	lines := []string{
		fmt.Sprintf("**流水线**：%s（%s）", p.Code, p.Name),
		fmt.Sprintf("**环境**：%s（%s）", e.Code, e.Name),
		fmt.Sprintf("**版本**：%s", version),
	}
	if r.StartedAt != nil && r.FinishedAt != nil {
		lines = append(lines, fmt.Sprintf("**耗时**：%s", r.FinishedAt.Sub(*r.StartedAt).Round(time.Second)))
	}
	if r.Operator != "" {
		lines = append(lines, fmt.Sprintf("**操作人**：%s", r.Operator))
	}
	if u := m.cfg.Control.Notify.DetailURL(m.cfg.Control.IngressDomain, m.cfg.Control.IngressPort, runID); u != "" {
		lines = append(lines, fmt.Sprintf("[查看运行详情](%s)", u))
	}
	title := fmt.Sprintf("发布成功：%s → %s", p.Code, e.Code)
	duration, detail := "", m.cfg.Control.Notify.DetailURL(m.cfg.Control.IngressDomain, m.cfg.Control.IngressPort, runID)
	if r.StartedAt != nil && r.FinishedAt != nil {
		duration = r.FinishedAt.Sub(*r.StartedAt).Round(time.Second).String()
	}
	m.sendNotify(runID, notify.Message{
		Title: title, Level: "success", Lines: lines,
		Template: notify.TemplateSucceeded,
		Variables: map[string]string{
			"title":        title,
			"pipeline":     p.Code,
			"pipelineName": p.Name,
			"environment":  e.Code,
			"envName":      e.Name,
			"version":      version,
			"stage":        "",
			"reason":       "",
			"operator":     r.Operator,
			"url":          detail,
			"duration":     duration,
		},
		Recipient: m.cfg.Control.Notify.SenderRecipient,
		DedupeKey: fmt.Sprintf("cd-run-%d-%s", runID, notify.TemplateSucceeded),
	})
}

func (m *Manager) failRun(runID int64, stage, logs string, cause error, e model.Environment, allowRestore bool) {
	stageName := map[string]string{
		model.StageBuild:    "构建",
		model.StageDeploy:   "部署",
		model.StageVerify:   "验证",
		model.StageRollback: "回滚部署",
	}[stage]
	if stageName == "" {
		stageName = stage
	}
	msg := strings.TrimSpace(stageName + " 失败：" + cause.Error())
	if len(msg) > 1000 {
		msg = clip(msg, 1000)
	}
	m.endStage(runID, model.StageStatusFailed, msg, logs)
	now := time.Now()
	m.patchRun(runID, map[string]any{
		"status": model.RunStatusFailed, "stage": model.StageDone, "log": capLog(logs),
		"error": msg, "finished_at": now, "update_time": now,
	})
	m.setEnvStatus(e.ID, model.EnvStatusFailed)
	// 放在恢复逻辑之前登记：defer 在函数返回时执行，此时 error 已带上
	// 「已自动恢复 / 恢复失败需人工介入」，通知内容才是最终结论。
	defer m.notifyFailure(runID, e, stageName)

	if allowRestore {
		if keep, ok := m.restoreTarget(e.ID, runID); ok {
			var p model.Pipeline
			if err := m.db.First(&p, keep.PipelineID).Error; err == nil {
				timeout := time.Duration(m.cfg.Runtime.CommandTimeoutSeconds) * time.Second
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				_, derr := m.runner.Deploy(ctx, m.deploySpec(p, e, keep.Version, keep.Image))
				cancel()
				if derr == nil {
					verify := m.verifySpec(p, e)
					verify.Timeout = 15 * time.Second
					if verr := m.runner.Verify(context.Background(), verify); verr == nil {
						m.recordAutoRestore(runID, e.ID, keep)
						m.appendError(runID, "已自动恢复稳定版本 "+keep.Version)
						return
					}
				}
			}
		}
		m.appendError(runID, "自动恢复失败，需人工介入")
		m.setEnvStatus(e.ID, model.EnvStatusFailed)
	}
}

// restoreTarget 选出这次失败要退回的那份发布。
//
// 失败的这次尝试不会改环境指针，所以「失败前真正在跑」的是 current；
// 只有 current 恰好就是失败版本（历史数据或人工改过）时，才退回 previous。
// 这里一律重新读库，不信调用方手里可能过期的环境快照。
func (m *Manager) restoreTarget(envID, runID int64) (model.Release, bool) {
	var cur model.Environment
	if err := m.db.First(&cur, envID).Error; err != nil {
		return model.Release{}, false
	}
	var r model.Run
	failedVersion := ""
	if err := m.db.Select("version").First(&r, runID).Error; err == nil {
		failedVersion = r.Version
	}
	try := func(id int64) (model.Release, bool) {
		if id <= 0 {
			return model.Release{}, false
		}
		var rel model.Release
		if err := m.db.First(&rel, id).Error; err != nil {
			return model.Release{}, false
		}
		if failedVersion != "" && rel.Version == failedVersion {
			return model.Release{}, false
		}
		return rel, true
	}
	if rel, ok := try(cur.CurrentReleaseID); ok {
		return rel, true
	}
	if cur.PreviousReleaseID != cur.CurrentReleaseID {
		return try(cur.PreviousReleaseID)
	}
	return model.Release{}, false
}

// recordAutoRestore 在自动恢复成功后校正环境指针。
//
// 恢复部署的是「失败前就在跑」的那份发布：正常路径下它本来就是 current，
// 指针无需移动，只补一条发布记录（这次确实重新部署过）并置 degraded。
// 只有指针恰好还指着更老的一版时才需要把它挪到恢复目标上。
// 状态保持 degraded：服务可用，但这次发布没成，需要人确认再决定是否重发。
func (m *Manager) recordAutoRestore(runID, envID int64, prev model.Release) {
	now := time.Now()
	err := m.db.Transaction(func(tx *gorm.DB) error {
		var cur model.Environment
		if err := tx.First(&cur, envID).Error; err != nil {
			return err
		}
		rel := model.Release{
			PipelineID: prev.PipelineID, EnvironmentID: envID, RunID: runID,
			Version: prev.Version, Image: prev.Image, Status: "deployed", CreateTime: now,
		}
		if err := tx.Create(&rel).Error; err != nil {
			return err
		}
		// 恢复也是一次「上线」，旧记录要让位，发布历史里只留一条 deployed。
		if err := tx.Model(&model.Release{}).
			Where("environment_id = ? AND status = ? AND id <> ?", envID, "deployed", rel.ID).
			Update("status", "superseded").Error; err != nil {
			return err
		}
		cols := map[string]any{
			"current_release_id": rel.ID,
			"current_version":    prev.Version,
			"status":             model.EnvStatusDegraded,
			"update_time":        now,
		}
		// 正常情况下失败前那份就是 previous；只有指针本来就指向 prev 时才跳过，
		// 免得把 previous 写成自己、回滚时原地打转。
		if cur.CurrentReleaseID != prev.ID {
			cols["previous_release_id"] = cur.CurrentReleaseID
			cols["previous_version"] = cur.CurrentVersion
		}
		return tx.Model(&model.Environment{}).Where("id = ?", envID).Updates(cols).Error
	})
	if err != nil {
		m.appendError(runID, "自动恢复后环境版本未更新："+err.Error())
	}
}

// notifyFailure 把失败结论推到外部通道（飞书群机器人）。
//
// 只发一次，异步进行：通知慢或挂了都不能拖住发布收尾，也不能改运行状态。
// 结果写进发布日志，方便事后确认「到底有没有通知出去」。
func (m *Manager) notifyFailure(runID int64, e model.Environment, stageName string) {
	if m.notify == nil {
		return
	}
	var r model.Run
	if err := m.db.First(&r, runID).Error; err != nil {
		return
	}
	var p model.Pipeline
	if err := m.db.First(&p, r.PipelineID).Error; err != nil {
		return
	}
	lines := []string{
		fmt.Sprintf("**流水线**：%s（%s）", p.Code, p.Name),
		fmt.Sprintf("**环境**：%s（%s）", e.Code, e.Name),
		fmt.Sprintf("**版本**：%s", r.Version),
		fmt.Sprintf("**失败阶段**：%s", stageName),
		fmt.Sprintf("**原因**：%s", clip(strings.TrimSpace(r.Error), 300)),
	}
	if r.Operator != "" {
		lines = append(lines, fmt.Sprintf("**操作人**：%s", r.Operator))
	}
	if u := m.cfg.Control.Notify.DetailURL(m.cfg.Control.IngressDomain, m.cfg.Control.IngressPort, runID); u != "" {
		lines = append(lines, fmt.Sprintf("[查看运行详情](%s)", u))
	}
	title := fmt.Sprintf("发布失败：%s → %s", p.Code, e.Code)
	detail := m.cfg.Control.Notify.DetailURL(m.cfg.Control.IngressDomain, m.cfg.Control.IngressPort, runID)
	vars := map[string]string{
		"title":       title,
		"pipeline":    p.Code,
		"pipelineName": p.Name,
		"environment": e.Code,
		"envName":     e.Name,
		"version":     r.Version,
		"stage":       stageName,
		"reason":      clip(strings.TrimSpace(r.Error), 300),
		"operator":    r.Operator,
		"url":         detail,
		"duration":    "",
	}
	m.sendNotify(runID, notify.Message{
		Title: title, Level: "error", Lines: lines,
		Template: notify.TemplateFailed, Variables: vars,
		Recipient: m.cfg.Control.Notify.SenderRecipient,
		// 幂等键按「运行+模板」：同一条运行的同一类通知无论重投几次只发一条。
		DedupeKey: fmt.Sprintf("cd-run-%d-%s", runID, notify.TemplateFailed),
	})
}

// sendNotify 异步发一条通知，并把结果写进运行记录与运行日志。
// 通知慢或失败都不能拖住发布收尾，更不能改运行状态。
func (m *Manager) sendNotify(runID int64, msg notify.Message) {
	notifier := m.notify
	if notifier == nil {
		return
	}
	// 先落 pending：进程在发送途中被重启时，控制台能看出「通知卡住了」而不是空白。
	m.recordNotify(runID, notify.Result{Status: "pending", Channel: m.cfg.Control.Notify.Channel})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := notifier.Notify(ctx, msg)
		if err != nil {
			if res.Error == "" {
				res.Error = err.Error()
			}
			if res.Status == "" {
				res.Status = "failed"
			}
			m.recordNotify(runID, res)
			m.appendLogLine(runID, fmt.Sprintf("[notify] 通知发送失败：%v", err))
			return
		}
		m.recordNotify(runID, res)
		m.appendLogLine(runID, "[notify] 通知已发送")
	}()
}

// recordNotify 把通知投递结果写到 t_run 的 notify_* 列（不动运行状态与 update_time）。
func (m *Manager) recordNotify(runID int64, res notify.Result) {
	if res.Channel == "" {
		res.Channel = m.cfg.Control.Notify.Channel
	}
	now := time.Now()
	updates := map[string]any{
		"notify_status":      res.Status,
		"notify_channel":     res.Channel,
		"notify_record_id":   res.RecordID,
		"notify_error":       clip(strings.TrimSpace(res.Error), 500),
		"notify_retry_count": res.RetryCount,
		"notify_time":        now,
	}
	if err := m.db.Model(&model.Run{}).Where("id = ?", runID).Updates(updates).Error; err != nil {
		log.Printf("record run notify failed: run=%d err=%v", runID, err)
	}
}

// RetryNotify 重发某次运行的通知（投递失败或卡在 pending 时人工兜底）。
// 走消息中心的「重发发送记录」，复用原记录与幂等键，不会重复留痕。
func (m *Manager) RetryNotify(ctx context.Context, runID int64) (notify.Result, error) {
	var r model.Run
	if err := m.db.First(&r, runID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return notify.Result{}, ErrNotFound
		}
		return notify.Result{}, err
	}
	resender, ok := m.notify.(interface {
		Resend(context.Context, int64) (notify.Result, error)
	})
	if !ok {
		return notify.Result{}, ErrInvalidInput
	}
	res, err := resender.Resend(ctx, r.NotifyRecordID)
	if res.Error == "" && err != nil {
		res.Error = err.Error()
	}
	if res.Status == "" && err != nil {
		res.Status = "failed"
	}
	m.recordNotify(runID, res)
	if err != nil {
		m.appendLogLine(runID, fmt.Sprintf("[notify] 重发通知失败：%v", err))
		return res, err
	}
	m.appendLogLine(runID, "[notify] 已重新排队发送通知")
	m.pollNotifyResult(runID, res.RecordID)
	return res, nil
}

// pollNotifyResult 在重发后回头确认最终投递结果：sender 的重发是异步入队，
// 接口只返回 pending，不轮询的话控制台会一直停在「待投递」。
// 最多查 90 秒；拿不到终态就保持 pending，下次手动重发或页面刷新仍可继续看。
func (m *Manager) pollNotifyResult(runID, recordID int64) {
	reader, ok := m.notify.(interface {
		Record(context.Context, int64) (notify.Result, error)
	})
	if !ok || recordID <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) {
			<-ticker.C
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			res, err := reader.Record(ctx, recordID)
			cancel()
			if err != nil {
				continue
			}
			if res.Status == "sent" || res.Status == "failed" {
				m.recordNotify(runID, res)
				return
			}
		}
	}()
}

// appendLogLine 往运行日志末尾补一行，不改状态。
func (m *Manager) appendLogLine(runID int64, line string) {
	var r model.Run
	if err := m.db.Select("log").First(&r, runID).Error; err != nil {
		return
	}
	m.saveLog(runID, strings.TrimRight(r.Log, "\n")+"\n"+line+"\n")
}

func (m *Manager) patchRun(runID int64, cols map[string]any) {
	cols["update_time"] = time.Now()
	m.db.Model(&model.Run{}).Where("id = ?", runID).Updates(cols)
}
func (m *Manager) saveLog(runID int64, logs string) {
	m.db.Model(&model.Run{}).Where("id = ?", runID).Updates(map[string]any{"log": capLog(logs), "update_time": time.Now()})
}

func (m *Manager) logOf(runID int64) string {
	var r model.Run
	m.db.Select("log").First(&r, runID)
	return r.Log
}

func (m *Manager) appendError(runID int64, extra string) {
	var r model.Run
	m.db.Select("error").First(&r, runID)
	msg := strings.TrimSpace(r.Error + "；" + extra)
	m.db.Model(&model.Run{}).Where("id = ?", runID).Updates(map[string]any{"error": msg, "update_time": time.Now()})
}

func (m *Manager) setEnvStatus(envID int64, status string) {
	m.db.Model(&model.Environment{}).Where("id = ?", envID).
		Updates(map[string]any{"status": status, "update_time": time.Now()})
}

func appendLog(b *strings.Builder, s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	b.WriteString(s)
	if !strings.HasSuffix(s, "\n") {
		b.WriteString("\n")
	}
}

func checkBuildContext(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("构建上下文不存在：%s: %w", dir, ErrInvalidInput)
	}
	if !info.IsDir() {
		return fmt.Errorf("构建上下文必须是目录：%s: %w", dir, ErrInvalidInput)
	}
	if _, err := os.Stat(filepath.Join(dir, "Dockerfile")); err != nil {
		return fmt.Errorf("构建上下文缺少 Dockerfile：%s: %w", dir, ErrInvalidInput)
	}
	return nil
}

func capLog(s string) string {
	const max = 400 << 10
	if len(s) <= max {
		return s
	}
	return clip(s[len(s)-max:], max)
}

func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "\n...[已截断]"
}

func containerName(pipelineCode, envCode string) string {
	return fmt.Sprintf("cicd-%s-%s", pipelineCode, envCode)
}

// k8sRuntime 判断发布目标是 Kubernetes（工作负载页可见）。
func (m *Manager) k8sRuntime() bool {
	return strings.EqualFold(strings.TrimSpace(m.cfg.Runtime.CLI), "k8s")
}

// deploySpec 按运行时组装部署参数：K8s 带上命名空间、入口域名与探针路径。
func (m *Manager) deploySpec(p model.Pipeline, e model.Environment, version, image string) runner.DeploySpec {
	spec := runner.DeploySpec{
		ContainerName: containerName(p.Code, e.Code),
		Image:         image,
		HostPort:      e.Port,
		ContainerPort: p.ContainerPort,
		Version:       version,
	}
	if m.k8sRuntime() {
		spec.Namespace = "fastarch-" + e.Code
		spec.IngressHost = m.ingressHost(p)
		spec.HealthPath = p.HealthPath
		if m.cfg.Control.Registry.Enabled() {
			spec.ImagePullSecret = m.cfg.Control.Registry.PullSecret
		}
		// 副本数、环境变量、资源配额、额外标签以期望状态为准：控制台改过的值
		// 不会因为跑一次流水线就被重置。
		spec.Replicas, spec.Env, spec.ResourcesJSON, spec.Labels = m.workloadExtras(spec.Namespace, spec.ContainerName)
	}
	return spec
}

// workloadExtras 读期望状态里那些「流水线配置之外」的字段。
func (m *Manager) workloadExtras(namespace, name string) (int, map[string]string, string, map[string]string) {
	if m.db == nil {
		return 0, nil, "", nil
	}
	var spec model.WorkloadSpec
	if err := m.db.Where("namespace = ? AND name = ?", namespace, name).Take(&spec).Error; err != nil {
		return 0, nil, "", nil
	}
	var env map[string]string
	if spec.EnvJSON != "" {
		_ = json.Unmarshal([]byte(spec.EnvJSON), &env)
	}
	var labels map[string]string
	if spec.LabelsJSON != "" {
		_ = json.Unmarshal([]byte(spec.LabelsJSON), &labels)
	}
	return int(spec.Replicas), env, spec.ResourcesJSON, labels
}

// recordWorkloadSpec 把本次发布的期望状态（镜像/端口/副本/探针/域名）写进 t_workload_spec，
// 作为控制台「期望 YAML」的来源；集群里的实际对象仍靠回读，不落库。
// wslc 运行时没有 K8s 对象，跳过。
func (m *Manager) recordWorkloadSpec(p model.Pipeline, e model.Environment, image string) {
	if !m.k8sRuntime() || m.db == nil {
		return
	}
	containerPort := p.ContainerPort
	if containerPort <= 0 {
		containerPort = 80
	}
	spec := &model.WorkloadSpec{
		Namespace:     "fastarch-" + e.Code,
		Name:          containerName(p.Code, e.Code),
		Kind:          "deployment",
		AppCode:       p.Code,
		Image:         image,
		Replicas:      1,
		ContainerPort: int32(containerPort),
		ServicePort:   int32(containerPort),
		HealthPath:    p.HealthPath,
		IngressHost:   m.ingressHost(p),
		Source:        model.WorkloadSourcePipeline,
	}
	if m.cfg.Control.Registry.Enabled() {
		spec.ImagePullSecret = m.cfg.Control.Registry.PullSecret
	}
	// 控制台里手工调过的副本数、环境变量、资源配额要留住：发布只覆盖镜像与流水线带来的字段，
	// 否则每次发布都会把手改的期望状态冲掉。
	var existing model.WorkloadSpec
	if err := m.db.Where("namespace = ? AND name = ?", spec.Namespace, spec.Name).Take(&existing).Error; err == nil {
		if existing.Replicas > 0 {
			spec.Replicas = existing.Replicas
		}
		spec.EnvJSON = existing.EnvJSON
		spec.ResourcesJSON = existing.ResourcesJSON
		spec.LabelsJSON = existing.LabelsJSON
	}
	spec.CreateTime = time.Now()
	spec.UpdateTime = spec.CreateTime
	if err := m.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "namespace"}, {Name: "name"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"kind", "app_code", "image", "replicas", "container_port", "service_port",
			"health_path", "ingress_host", "image_pull_secret", "env_json",
			"resources_json", "labels_json", "source", "update_time",
		}),
	}).Create(spec).Error; err != nil {
		log.Printf("[release] 记录工作负载期望状态失败: %v", err)
	}
}

// imageRef 生成一次发布使用的完整镜像引用。
// 配了仓库时是 <registry>/<project>/<repo>:<version>（节点自己拉）；
// 没配仓库时是 <pipeline.image>:<version>（构建好后灌进 kind 节点）。
func (m *Manager) imageRef(p model.Pipeline, version string) string {
	reg := m.cfg.Control.Registry
	if base := reg.RepoRef(p.Image); base != "" {
		return base + ":" + version
	}
	return p.Image + ":" + version
}

// verifySpec 按运行时组装健康检查：K8s 经统一入口、按 Host 头回源到对应应用。
func (m *Manager) verifySpec(p model.Pipeline, e model.Environment) runner.VerifySpec {
	if m.k8sRuntime() {
		// 服务自己就在集群里：直连工作负载的 Service DNS，不绕宿主入口。
		if m.cfg.Control.VerifyInCluster {
			port := p.ContainerPort
			if port <= 0 {
				port = 80
			}
			return runner.VerifySpec{
				URL: fmt.Sprintf("http://%s.%s.svc.cluster.local:%d%s",
					containerName(p.Code, e.Code), "fastarch-"+e.Code, port, p.HealthPath),
				Timeout: 20 * time.Second,
			}
		}
		port := m.cfg.Control.IngressPort
		if port <= 0 {
			port = 80
		}
		return runner.VerifySpec{
			URL:     fmt.Sprintf("http://127.0.0.1:%d%s", port, p.HealthPath),
			Host:    m.ingressHost(p),
			Timeout: 20 * time.Second,
		}
	}
	return runner.VerifySpec{URL: strings.TrimRight(e.URL, "/") + p.HealthPath, Timeout: 20 * time.Second}
}

func (m *Manager) ingressHost(p model.Pipeline) string {
	domain := strings.TrimSpace(m.cfg.Control.IngressDomain)
	if domain == "" {
		domain = "fastarch.local"
	}
	return p.Code + "." + domain
}
