package release

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"cd-service/conf"
	"cd-service/pkg/model"
	"cd-service/pkg/notify"
	"cd-service/pkg/runner"
	"cd-service/pkg/source"
)

type FakeRunner struct {
	mu        sync.Mutex
	builds    int
	deploys   int
	verifies  int
	pushes    int
	buildErr  error
	deployErr error
	verifyErr error
	pushErr   error
	// verifyFailTimes > 0 时前 N 次 Verify 失败，用来模拟「发布验不过、但恢复上一版能通过」。
	verifyFailTimes int
	buildGate       chan struct{}
	release         chan struct{}
	buildOnce       sync.Once
}

func (f *FakeRunner) Build(ctx context.Context, spec runner.BuildSpec) (string, error) {
	f.mu.Lock()
	f.builds++
	f.mu.Unlock()
	if f.buildGate != nil {
		f.buildOnce.Do(func() { close(f.buildGate) })
		select {
		case <-ctx.Done():
		case <-f.release:
		}
	}
	if f.buildErr != nil {
		return "[build] fake failed\n", f.buildErr
	}
	return fmt.Sprintf("[build] %s OK\n", spec.Image), nil
}

func (f *FakeRunner) Deploy(ctx context.Context, spec runner.DeploySpec) (string, error) {
	f.mu.Lock()
	f.deploys++
	f.mu.Unlock()
	if f.deployErr != nil {
		return "[deploy] fake failed\n", f.deployErr
	}
	return fmt.Sprintf("[deploy] %s -> port %d OK\n", spec.Image, spec.HostPort), nil
}

func (f *FakeRunner) Verify(ctx context.Context, spec runner.VerifySpec) error {
	f.mu.Lock()
	f.verifies++
	fail := f.verifyFailTimes > 0
	if fail {
		f.verifyFailTimes--
	}
	f.mu.Unlock()
	if fail {
		return errors.New("health check refused")
	}
	if f.verifyErr != nil {
		return f.verifyErr
	}
	return nil
}

func (f *FakeRunner) StopContainer(ctx context.Context, name string) error { return nil }

// Push 让 FakeRunner 具备 Pusher 能力，测试「仓库不可用 → 修复后从 push 重试」。
func (f *FakeRunner) Push(ctx context.Context, spec runner.PushSpec) (string, error) {
	f.mu.Lock()
	f.pushes++
	err := f.pushErr
	f.mu.Unlock()
	if err != nil {
		return "[push] fake failed\n", err
	}
	return fmt.Sprintf("[push] %s OK\n", spec.Image), nil
}

func (f *FakeRunner) counts() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.builds, f.deploys, f.verifies
}

func (f *FakeRunner) pushCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pushes
}

// FakeSource 按 pipeline/build_context 造一个带 Dockerfile 的临时 checkout。
type FakeSource struct {
	Base string
}

func (f *FakeSource) Fetch(_ context.Context, spec source.Spec) (source.Result, error) {
	dir := filepath.Join(f.Base, fmt.Sprintf("%s-%d", spec.Pipeline, spec.RunID))
	ctxDir := filepath.Join(dir, "cd-service", "examples", "demo-web")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		return source.Result{}, err
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
		return source.Result{}, err
	}
	return source.Result{Dir: dir, CommitSHA: "abcdef1234567890", Log: "[source] fake clone\n"}, nil
}

func (f *FakeSource) Cleanup(dir string) error { return os.RemoveAll(dir) }

func setup(t *testing.T) (*Manager, *FakeRunner, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:cdtest_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Pipeline{}, &model.Environment{}, &model.Run{}, &model.Release{}, &model.Approval{}, &model.RunStage{}, &model.Artifact{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := time.Now()
	db.Create(&model.Pipeline{ID: 1, Code: "demo-web", Name: "Demo", Image: "cicd/demo-web",
		RepoURL: "https://example.com/acme/demo.git", BranchFilter: "main",
		BuildContext: "cd-service/examples/demo-web", ContainerPort: 80, HealthPath: "/healthz", Enabled: true,
		CreateTime: now, UpdateTime: now})
	db.Create(&model.Environment{ID: 1, Code: "dev", Name: "开发环境", Runtime: "wslc",
		URL: "http://127.0.0.1:8088", Port: 8088, RequiresApproval: false, Status: "ready", CreateTime: now, UpdateTime: now})
	db.Create(&model.Environment{ID: 2, Code: "prod", Name: "生产环境", Runtime: "wslc",
		URL: "http://127.0.0.1:8089", Port: 8089, RequiresApproval: true, Status: "ready", CreateTime: now, UpdateTime: now})

	cfg := &conf.Config{}
	cfg.Runtime.CommandTimeoutSeconds = 5
	fr := &FakeRunner{}
	m := NewManager(db, fr, cfg)
	m.fetcher = &FakeSource{Base: t.TempDir()}
	return m, fr, db
}

func waitStatus(t *testing.T, db *gorm.DB, id int64, want string) model.Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var r model.Run
		if err := db.First(&r, id).Error; err == nil && r.Status == want {
			return r
		}
		time.Sleep(20 * time.Millisecond)
	}
	var r model.Run
	db.First(&r, id)
	t.Fatalf("run %d status=%s want=%s error=%s", id, r.Status, want, r.Error)
	return r
}

func TestCreateRunRecordsFlowTask(t *testing.T) {
	m, _, db := setup(t)
	run, err := m.CreateRun("demo-web", "dev", "0.1.0", "tester", "128")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	if run.TaskID != "128" {
		t.Fatalf("task_id=%q want 128", run.TaskID)
	}
	waitStatus(t, db, run.ID, model.RunStatusSucceeded)
}

func TestDevReleaseSucceeds(t *testing.T) {
	m, fr, db := setup(t)
	run, err := m.CreateRun("demo-web", "dev", "0.1.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	if final.SourceRef != "main" || final.CommitSHA != "abcdef1234567890" {
		t.Fatalf("source ref=%q commit=%q", final.SourceRef, final.CommitSHA)
	}
	if !strings.Contains(final.Log, "[build]") || !strings.Contains(final.Log, "[deploy]") {
		t.Fatalf("log missing stages: %s", final.Log)
	}
	b, d, v := fr.counts()
	if b != 1 || d != 1 || v != 1 {
		t.Fatalf("runner counts build=%d deploy=%d verify=%d", b, d, v)
	}
	var env model.Environment
	db.First(&env, 1)
	if env.CurrentVersion != "0.1.0" || env.PreviousVersion != "" {
		t.Fatalf("env versions current=%q previous=%q", env.CurrentVersion, env.PreviousVersion)
	}
	var releases int64
	db.Model(&model.Release{}).Where("environment_id = ?", 1).Count(&releases)
	if releases != 1 {
		t.Fatalf("releases=%d", releases)
	}
	var stages []model.RunStage
	db.Where("run_id = ?", run.ID).Order("seq").Find(&stages)
	// checkout → build → push（没配仓库为 skipped）→ deploy → verify，阶段粒度可用于逐段追溯。
	wantStages := []struct {
		name   string
		status string
	}{
		{model.StageCheckout, model.StageStatusSucceeded},
		{model.StageBuild, model.StageStatusSucceeded},
		{model.StagePush, model.StageStatusSkipped},
		{model.StageDeploy, model.StageStatusSucceeded},
		{model.StageVerify, model.StageStatusSucceeded},
	}
	if len(stages) != len(wantStages) {
		t.Fatalf("stages=%d want %d: %+v", len(stages), len(wantStages), stages)
	}
	for i, want := range wantStages {
		if stages[i].Name != want.name || stages[i].Status != want.status {
			t.Fatalf("stage[%d]=%s/%s want %s/%s", i, stages[i].Name, stages[i].Status, want.name, want.status)
		}
		if stages[i].Seq != i+1 {
			t.Fatalf("stage[%d] seq=%d want %d", i, stages[i].Seq, i+1)
		}
		if stages[i].StartedAt == nil || stages[i].FinishedAt == nil {
			t.Fatalf("stage[%d] missing timestamps", i)
		}
		if stages[i].Log == "" {
			t.Fatalf("stage[%d] %s missing log", i, want.name)
		}
		if stages[i].OutputsJSON == "" {
			t.Fatalf("stage[%d] %s missing outputs", i, want.name)
		}
	}
	// 产物台账：源码提交、镜像、部署目标、入口地址各一条。
	var artifacts []model.Artifact
	db.Where("run_id = ?", run.ID).Order("id").Find(&artifacts)
	kinds := map[string]bool{}
	for _, a := range artifacts {
		kinds[a.Kind] = true
	}
	for _, want := range []string{
		model.ArtifactKindCommit, model.ArtifactKindImage,
		model.ArtifactKindDeployment, model.ArtifactKindEndpoint,
	} {
		if !kinds[want] {
			t.Fatalf("缺少产物 %s：%+v", want, artifacts)
		}
	}
}

func TestProdWaitsForApproval(t *testing.T) {
	m, fr, db := setup(t)
	run, err := m.CreateRun("demo-web", "prod", "0.2.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusAwaitingApproval)
	if _, d, _ := fr.counts(); d != 0 {
		t.Fatalf("deploy must not run before approval, deploys=%d", d)
	}
	if err := m.Approve(run.ID, "boss", "looks good"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	if _, d, _ := fr.counts(); d != 1 {
		t.Fatalf("deploys=%d", d)
	}
	var a model.Approval
	db.Where("run_id = ?", run.ID).First(&a)
	if a.Status != "approved" || a.Approver != "boss" || a.Comment != "looks good" {
		t.Fatalf("approval=%+v", a)
	}
	if final.Error != "" {
		t.Fatalf("unexpected error: %s", final.Error)
	}
}

func TestProdRejectKeepsEnvironment(t *testing.T) {
	m, fr, db := setup(t)
	run, err := m.CreateRun("demo-web", "prod", "0.2.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusAwaitingApproval)
	if err := m.Reject(run.ID, "boss", "not yet"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusRejected)
	if !strings.Contains(final.Error, "not yet") {
		t.Fatalf("error=%q", final.Error)
	}
	var env model.Environment
	db.First(&env, 2)
	if env.CurrentVersion != "" || env.CurrentReleaseID != 0 {
		t.Fatalf("env changed on reject: %+v", env)
	}
	if _, d, _ := fr.counts(); d != 0 {
		t.Fatalf("deploys=%d", d)
	}
}

func TestBuildFailureStopsRelease(t *testing.T) {
	m, fr, db := setup(t)
	fr.buildErr = errors.New("docker build failed")
	run, err := m.CreateRun("demo-web", "dev", "0.3.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusFailed)
	if !strings.Contains(final.Error, "构建") {
		t.Fatalf("error=%q", final.Error)
	}
	if _, d, _ := fr.counts(); d != 0 {
		t.Fatalf("deploys=%d", d)
	}
	var env model.Environment
	db.First(&env, 1)
	if env.CurrentVersion != "" {
		t.Fatalf("env changed: %+v", env)
	}
}
// TestRetryFromPushReusesCompletedStages：仓库不可用导致 push 失败，仓库恢复后重试只重跑 push 之后，
// checkout/build 不重复执行，阶段时间线仍然只有一份。
func TestRetryFromPushReusesCompletedStages(t *testing.T) {
	m, fr, db := setup(t)
	// 仓库地址指向本机不可用端口：push 走 FakeRunner，manifest 查询会立刻被拒绝，不拖慢测试。
	m.cfg.Control.Registry = conf.RegistryConfig{
		URL: "127.0.0.1:1", Project: "fastarch", Username: "admin", Password: "harbor",
	}
	fr.pushErr = errors.New("registry connection refused")
	run, err := m.CreateRun("demo-web", "dev", "0.9.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusFailed)
	if !strings.Contains(final.Error, "推送") {
		t.Fatalf("error=%q want 推送失败", final.Error)
	}
	if b, d, _ := fr.counts(); b != 1 || d != 0 {
		t.Fatalf("builds=%d deploys=%d want 1/0", b, d)
	}

	// 仓库恢复后从 push 重试：构建不再重跑，部署正常执行。
	fr.mu.Lock()
	fr.pushErr = nil
	fr.mu.Unlock()
	if _, err := m.RetryRun(run.ID, "retryer"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	done := waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	if b, d, _ := fr.counts(); b != 1 || d != 1 {
		t.Fatalf("after retry builds=%d deploys=%d want 1/1", b, d)
	}
	if n := fr.pushCount(); n != 2 {
		t.Fatalf("pushes=%d want 2", n)
	}
	if !strings.Contains(done.Log, "[retry] 从 push 阶段重试") {
		t.Fatalf("log missing retry marker: %q", done.Log)
	}

	var stages []model.RunStage
	db.Where("run_id = ?", run.ID).Order("seq ASC").Find(&stages)
	want := []string{model.StageCheckout, model.StageBuild, model.StagePush, model.StageDeploy, model.StageVerify}
	if len(stages) != len(want) {
		t.Fatalf("stages=%d want %d: %+v", len(stages), len(want), stages)
	}
	for i, name := range want {
		if stages[i].Name != name || stages[i].Status != model.StageStatusSucceeded {
			t.Fatalf("stage[%d]=%s/%s want %s/succeeded", i, stages[i].Name, stages[i].Status, name)
		}
	}
}

// TestRetryFromVerifyRerunsOnlyHealthCheck：健康检查失败后重试不重建工作负载，只重做检查。
func TestRetryFromVerifyRerunsOnlyHealthCheck(t *testing.T) {
	m, fr, db := setup(t)
	fr.verifyFailTimes = 1
	run, err := m.CreateRun("demo-web", "dev", "0.9.1", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusFailed)
	if _, d, _ := fr.counts(); d != 1 {
		t.Fatalf("deploys=%d want 1", d)
	}

	if _, err := m.RetryRun(run.ID, "retryer"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	if _, d, v := fr.counts(); d != 1 || v != 2 {
		t.Fatalf("deploys=%d verifies=%d want 1/2", d, v)
	}
}

// TestRetryRejectsNonFailedRun：只有 failed 的运行可以重试，成功的拒绝。
func TestRetryRejectsNonFailedRun(t *testing.T) {
	m, _, db := setup(t)
	run, err := m.CreateRun("demo-web", "dev", "0.9.2", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	if _, err := m.RetryRun(run.ID, "retryer"); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("retry succeeded run err=%v want ErrStateConflict", err)
	}
}

func TestRollbackUsesPreviousReleaseWithoutBuild(t *testing.T) {
	m, fr, db := setup(t)
	now := time.Now()
	prev := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 1, Version: "0.1.0", Image: "cicd/demo-web:0.1.0", Status: "superseded", CreateTime: now}
	cur := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 2, Version: "0.2.0", Image: "cicd/demo-web:0.2.0", Status: "deployed", CreateTime: now}
	db.Create(&prev)
	db.Create(&cur)
	db.Model(&model.Environment{}).Where("id = ?", 1).Updates(map[string]any{
		"current_release_id": cur.ID, "previous_release_id": prev.ID,
		"current_version": "0.2.0", "previous_version": "0.1.0",
	})

	run, err := m.Rollback("dev", "ops")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	if !strings.Contains(final.Log, "[deploy]") || strings.Contains(final.Log, "[build]") {
		t.Fatalf("rollback log should deploy without build: %s", final.Log)
	}
	b, d, _ := fr.counts()
	if b != 0 || d != 1 {
		t.Fatalf("builds=%d deploys=%d", b, d)
	}
	var env model.Environment
	db.First(&env, 1)
	if env.CurrentVersion != "0.1.0" || env.PreviousVersion != "0.2.0" {
		t.Fatalf("env after rollback current=%q previous=%q", env.CurrentVersion, env.PreviousVersion)
	}
}

func TestAutoRestorePointsEnvironmentAtRunningVersion(t *testing.T) {
	m, fr, db := setup(t)
	fr.verifyFailTimes = 1 // 新版本验不过，恢复上一版时放行
	now := time.Now()
	prev := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 101, Version: "0.1.0", Image: "cicd/demo-web:0.1.0", Status: "superseded", CreateTime: now}
	cur := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 102, Version: "0.2.0", Image: "cicd/demo-web:0.2.0", Status: "deployed", CreateTime: now}
	db.Create(&prev)
	db.Create(&cur)
	db.Model(&model.Environment{}).Where("id = ?", 1).Updates(map[string]any{
		"current_release_id": cur.ID, "previous_release_id": prev.ID,
		"current_version": "0.2.0", "previous_version": "0.1.0",
	})

	run, err := m.CreateRun("demo-web", "dev", "0.3.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusFailed)
	// 失败的这次没改过指针，失败前真正在跑的是 0.2.0，就该退回 0.2.0 而不是更老的 0.1.0。
	if !strings.Contains(final.Error, "已自动恢复稳定版本 0.2.0") {
		t.Fatalf("恢复版本不对：%q", final.Error)
	}

	var env model.Environment
	db.First(&env, 1)
	if env.CurrentVersion != "0.2.0" {
		t.Fatalf("current_version=%q，应停留在真正在跑的 0.2.0", env.CurrentVersion)
	}
	if env.PreviousVersion != "0.1.0" {
		t.Fatalf("previous_version=%q，不应被这次失败污染", env.PreviousVersion)
	}
	if env.Status != model.EnvStatusDegraded {
		t.Fatalf("status=%q，恢复成功应标记 degraded（可用但这次发布失败）", env.Status)
	}
	// 发布历史里要能查到这次恢复，否则翻记录会以为环境凭空重发过。
	var rel model.Release
	if err := db.Where("run_id = ?", run.ID).First(&rel).Error; err != nil {
		t.Fatalf("没有为自动恢复写发布记录：%v", err)
	}
	if rel.Version != "0.2.0" || rel.EnvironmentID != 1 {
		t.Fatalf("恢复记录不对：%+v", rel)
	}
	if env.CurrentReleaseID != rel.ID {
		t.Fatalf("current_release_id=%d，应指向恢复记录 %d", env.CurrentReleaseID, rel.ID)
	}
}

// 失败版本的指针若已被改到 current（历史数据/人工干预），退回 previous。
func TestRestoreFallsBackToPreviousWhenCurrentIsFailedVersion(t *testing.T) {
	m, fr, db := setup(t)
	fr.verifyFailTimes = 1
	now := time.Now()
	prev := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 101, Version: "0.1.0", Image: "cicd/demo-web:0.1.0", Status: "superseded", CreateTime: now}
	bad := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 102, Version: "0.3.0", Image: "cicd/demo-web:0.3.0", Status: "deployed", CreateTime: now}
	db.Create(&prev)
	db.Create(&bad)
	db.Model(&model.Environment{}).Where("id = ?", 1).Updates(map[string]any{
		"current_release_id": bad.ID, "previous_release_id": prev.ID,
		"current_version": "0.3.0", "previous_version": "0.1.0",
	})

	run, err := m.CreateRun("demo-web", "dev", "0.3.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	final := waitStatus(t, db, run.ID, model.RunStatusFailed)
	if !strings.Contains(final.Error, "已自动恢复稳定版本 0.1.0") {
		t.Fatalf("应退回 previous 0.1.0，实际：%q", final.Error)
	}
	var env model.Environment
	db.First(&env, 1)
	if env.CurrentVersion != "0.1.0" || env.PreviousVersion != "0.3.0" {
		t.Fatalf("指针不对：current=%q previous=%q", env.CurrentVersion, env.PreviousVersion)
	}
}

// fakeNotifier 记录通知调用，用来断言失败会外发、成功不会外发。
type fakeNotifier struct {
	mu    sync.Mutex
	calls []notify.Message
}

func (f *fakeNotifier) Notify(_ context.Context, m notify.Message) (notify.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, m)
	return notify.Result{Status: "sent", Channel: "feishu", RecordID: int64(len(f.calls))}, nil
}

func (f *fakeNotifier) snapshot() []notify.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]notify.Message{}, f.calls...)
}

func TestFailureNotifiesOnce(t *testing.T) {
	m, fr, db := setup(t)
	n := &fakeNotifier{}
	m.notify = n
	now := time.Now()
	prev := model.Release{PipelineID: 1, EnvironmentID: 1, RunID: 201, Version: "0.1.0", Image: "cicd/demo-web:0.1.0", Status: "superseded", CreateTime: now}
	db.Create(&prev)
	db.Model(&model.Environment{}).Where("id = ?", 1).Updates(map[string]any{
		"previous_release_id": prev.ID, "previous_version": "0.1.0",
	})
	fr.verifyFailTimes = 1

	run, err := m.CreateRun("demo-web", "dev", "0.3.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusFailed)

	// 通知是异步的，等它落地。
	deadline := time.Now().Add(2 * time.Second)
	var calls []notify.Message
	for time.Now().Before(deadline) {
		if calls = n.snapshot(); len(calls) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(calls) != 1 {
		t.Fatalf("应恰好通知一次，实际 %d 次", len(calls))
	}
	if calls[0].Level != "error" || !strings.Contains(calls[0].Title, "发布失败") {
		t.Fatalf("通知标题/级别不对：%+v", calls[0])
	}
	body := strings.Join(calls[0].Lines, "\n")
	for _, want := range []string{"demo-web", "dev", "0.3.0", "验证", "已自动恢复稳定版本"} {
		if !strings.Contains(body, want) {
			t.Fatalf("通知里缺少 %q：\n%s", want, body)
		}
	}
	// 走消息中心时靠模板 + 变量发出去，缺一个 sender 都会拒绝，所以这里按契约校验。
	if calls[0].Template != notify.TemplateFailed {
		t.Fatalf("模板 code 不对：%q", calls[0].Template)
	}
	for _, k := range []string{"pipeline", "environment", "version", "stage", "reason", "operator", "url", "duration"} {
		if _, ok := calls[0].Variables[k]; !ok {
			t.Fatalf("模板变量缺少 %q：%v", k, calls[0].Variables)
		}
	}
	if calls[0].Variables["stage"] != "验证" {
		t.Fatalf("失败阶段变量不对：%q", calls[0].Variables["stage"])
	}
}

func TestSuccessDoesNotNotify(t *testing.T) {
	m, _, db := setup(t)
	n := &fakeNotifier{}
	m.notify = n
	run, err := m.CreateRun("demo-web", "dev", "0.4.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	time.Sleep(100 * time.Millisecond)
	if calls := n.snapshot(); len(calls) != 0 {
		t.Fatalf("成功发布不该通知，实际 %d 次", len(calls))
	}
}

// 成功通知默认关闭；按环境 code 或 all 打开后才发，避免日常刷屏。
func TestSuccessNotifyRespectsScope(t *testing.T) {
	cases := []struct {
		scope   string
		envCode string
		want    int
	}{
		{"", "dev", 0},
		{"prod", "dev", 0},
		{"dev", "dev", 1},
		{"all", "dev", 1},
	}
	for _, c := range cases {
		m, _, db := setup(t)
		n := &fakeNotifier{}
		m.notify = n
		m.cfg.Control.Notify.OnSuccess = c.scope
		run, err := m.CreateRun("demo-web", c.envCode, "0.5.0", "tester")
		if err != nil {
			t.Fatalf("create run(%s,%s): %v", c.scope, c.envCode, err)
		}
		waitStatus(t, db, run.ID, model.RunStatusSucceeded)
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) && len(n.snapshot()) == 0 && c.want > 0 {
			time.Sleep(20 * time.Millisecond)
		}
		if got := len(n.snapshot()); got != c.want {
			t.Fatalf("scope=%q env=%q 通知次数=%d，期望 %d", c.scope, c.envCode, got, c.want)
		}
		if c.want == 1 {
			call := n.snapshot()[0]
			if call.Level != "success" || !strings.Contains(call.Title, "发布成功") {
				t.Fatalf("成功通知标题/级别不对：%+v", call)
			}
		}
	}
}

// 流水线自己的「成功也通知」开关：全局 on_success 留空时也能发。
func TestPipelineNotifyOnSuccessOverridesGlobalScope(t *testing.T) {
	m, _, db := setup(t)
	n := &fakeNotifier{}
	m.notify = n
	db.Model(&model.Pipeline{}).Where("id = ?", 1).Update("notify_on_success", true)

	run, err := m.CreateRun("demo-web", "dev", "0.6.0", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusSucceeded)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && len(n.snapshot()) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	calls := n.snapshot()
	if len(calls) != 1 {
		t.Fatalf("开了开关应通知一次，实际 %d 次", len(calls))
	}
	if calls[0].Level != "success" || !strings.Contains(calls[0].Title, "发布成功") {
		t.Fatalf("成功通知标题/级别不对：%+v", calls[0])
	}
	if !strings.Contains(strings.Join(calls[0].Lines, "\n"), "0.6.0") {
		t.Fatalf("通知里没带版本号：%v", calls[0].Lines)
	}
	if calls[0].Template != notify.TemplateSucceeded || calls[0].Variables["version"] != "0.6.0" {
		t.Fatalf("成功通知模板/变量不对：%+v", calls[0])
	}
}

// 关掉开关 + 全局留空 → 成功不发。
func TestPipelineNotifyOnSuccessOffStaysSilent(t *testing.T) {
	m, _, db := setup(t)
	n := &fakeNotifier{}
	m.notify = n
	run, err := m.CreateRun("demo-web", "dev", "0.6.1", "tester")
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	waitStatus(t, db, run.ID, model.RunStatusSucceeded)
	time.Sleep(200 * time.Millisecond)
	if got := len(n.snapshot()); got != 0 {
		t.Fatalf("开关关闭不该通知，实际 %d 次", got)
	}
}

func TestConcurrentRunRejected(t *testing.T) {
	m, fr, db := setup(t)
	fr.buildGate = make(chan struct{})
	fr.release = make(chan struct{})
	r1, err := m.CreateRun("demo-web", "dev", "1.0.0", "tester")
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	<-fr.buildGate
	if _, err := m.CreateRun("demo-web", "dev", "1.0.1", "tester"); err == nil || !errors.Is(err, ErrEnvBusy) {
		t.Fatalf("second run error=%v, want ErrEnvBusy", err)
	}
	var count int64
	db.Model(&model.Run{}).Count(&count)
	if count != 1 {
		t.Fatalf("runs=%d", count)
	}
	fr.buildErr = errors.New("released for test")
	close(fr.release)
	waitStatus(t, db, r1.ID, model.RunStatusFailed)
}

func TestInvalidVersion(t *testing.T) {
	m, _, _ := setup(t)
	for _, v := range []string{"", "with space", strings.Repeat("a", 33), "中文版本"} {
		if _, err := m.CreateRun("demo-web", "dev", v, "tester"); !errors.Is(err, ErrInvalidVersion) {
			t.Fatalf("version %q error=%v", v, err)
		}
	}
}
