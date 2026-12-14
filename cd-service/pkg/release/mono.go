package release

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"cd-service/pkg/model"
	"cd-service/pkg/runner"
)

// 服务清单（仓库根的 fastarch.yaml）：
//
//	services:
//	  iam:
//	    dir: iam-service
//	    image: airepo/fastarch-iam
//	    port: 9100
//	    health: /healthz
//	    workload: iam          # 集群里的 Deployment 名，默认取服务名
//	    deploy: true           # 默认 true
//	    build_args:            # 额外构建参数；TAG/SERVICE/GIT_SHA 由 cd 自动填
//	      CMD: iam
//	shared:                    # 改了这些目录，所有服务都要重发
//	  - idl
//	  - contrib
type serviceManifest struct {
	Services map[string]manifestService `yaml:"services"`
	Shared   []string                   `yaml:"shared"`
}

type manifestService struct {
	Dir       string            `yaml:"dir"`
	Image     string            `yaml:"image"`
	Dockerfile string           `yaml:"dockerfile"`
	Workload  string            `yaml:"workload"`
	Namespace string            `yaml:"namespace"`
	Port      int               `yaml:"port"`
	Health    string            `yaml:"health"`
	Deploy    *bool             `yaml:"deploy"`
	BuildArgs map[string]string `yaml:"build_args"`
}

// executeMono 是 monorepo 模式的发布主体：读清单 → 算受影响服务 → 逐个构建/推送/部署/校验。
// 版本号、服务目录、镜像 tag 全部在这里由 cd 自己推导，流水线配置里不写死。
func (m *Manager) executeMono(runID int64, p model.Pipeline, e model.Environment, repoDir, version, ref string, logs *strings.Builder) {
	if !m.k8sRuntime() {
		m.failRun(runID, model.StageBuild, logs.String(),
			fmt.Errorf("monorepo 模式只支持 kubernetes 运行时（当前 runtime.cli=%s）", m.cfg.Runtime.CLI), e, false)
		return
	}

	m.beginStage(runID, "detect", logs)
	raw, err := readRepoFile(repoDir, p.Manifest)
	if err != nil {
		m.failRun(runID, "detect", logs.String(), fmt.Errorf("读取服务清单 %s 失败：%w", p.Manifest, err), e, false)
		return
	}
	var mf serviceManifest
	mf, err = parseManifest(raw)
	if err != nil {
		m.failRun(runID, "detect", logs.String(), fmt.Errorf("解析服务清单 %s 失败：%w", p.Manifest, err), e, false)
		return
	}
	if len(mf.Services) == 0 {
		m.failRun(runID, "detect", logs.String(), fmt.Errorf("服务清单 %s 里没有 services", p.Manifest), e, false)
		return
	}
	changed, base, note := m.affectedServices(p, repoDir, mf, runID, logs)
	for _, line := range note {
		appendLog(logs, line)
	}

	keys := make([]string, 0, len(mf.Services))
	for k := range mf.Services {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	plan := make([]string, 0, len(keys))
	for _, k := range keys {
		if changed[k] {
			plan = append(plan, k)
		}
	}
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"manifest": p.Manifest, "base": base, "changed": len(plan), "services": plan,
	})

	if len(plan) == 0 {
		appendLog(logs, "[detect] 本次提交只改了文档/无关目录，没有服务需要发布\n")
		m.completeRun(runID, p, e, version, "-", logs.String())
		return
	}

	images := make([]string, 0, len(plan))
	for _, key := range plan {
		svc := mf.Services[key]
		if strings.TrimSpace(svc.Dir) == "" {
			m.failRun(runID, "build:"+key, logs.String(), fmt.Errorf("服务 %s 缺少 dir", key), e, false)
			return
		}
		if strings.TrimSpace(svc.Image) == "" {
			m.failRun(runID, "build:"+key, logs.String(), fmt.Errorf("服务 %s 缺少 image", key), e, false)
			return
		}
		image := m.monoImageRef(svc.Image, version)
		if !m.monoBuild(runID, e, key, svc, repoDir, version, image, logs) {
			return
		}
		if !m.monoPush(runID, e, key, image, logs) {
			return
		}
		if svc.deployEnabled() {
			if !m.monoDeploy(runID, p, e, key, svc, version, image, logs) {
				return
			}
		}
		images = append(images, image)
	}
	m.completeRun(runID, p, e, version, releaseImage(images), logs.String())
}

// releaseImage 把「本次发布的多个镜像」压成一个能落库的短标识：
// t_release.image 是 varchar(255)，六个服务的完整引用放不下。
func releaseImage(images []string) string {
	if len(images) == 0 {
		return "-"
	}
	summary := images[0]
	if len(images) > 1 {
		summary = fmt.Sprintf("%s (+%d)", images[0], len(images)-1)
	}
	if len(summary) > 255 {
		summary = summary[:255]
	}
	return summary
}

// affectedServices 用上一次成功发布的 commit 做 base，和本次 commit 做 diff。
// 取不到 base（首次发布 / 浅克隆不够）时退化为「全部服务」，保证不漏发。
func (m *Manager) affectedServices(p model.Pipeline, repoDir string, mf serviceManifest, runID int64, logs *strings.Builder) (map[string]bool, string, []string) {
	all := map[string]bool{}
	for k := range mf.Services {
		all[k] = true
	}
	var note []string
	base := m.lastSucceededCommit(p.ID, runID)
	if base == "" {
		note = append(note, "[detect] 找不到上一次成功发布的提交，本次全量发布\n")
		return all, "", note
	}
	out, err := gitOutput(repoDir, "diff", "--name-only", base+"..HEAD")
	if err != nil {
		note = append(note, fmt.Sprintf("[detect] diff %s..HEAD 失败（%v），本次全量发布\n", shortSHA(base), err))
		return all, base, note
	}
	files := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(files) == 1 && files[0] == "" {
		note = append(note, fmt.Sprintf("[detect] %s..HEAD 没有文件变更，只发清单里标了 always 的服务\n", shortSHA(base)))
		return map[string]bool{}, base, note
	}
	res := map[string]bool{}
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		shared := manifestRoot(p.Manifest)
		if manifestMatches(f, mf.Shared) || (shared != "" && manifestMatches(f, []string{shared})) {
			for k := range all {
				res[k] = true
			}
			break
		}
		for k, svc := range mf.Services {
			if manifestMatches(f, []string{svc.Dir}) {
				res[k] = true
			}
		}
	}
	note = append(note, fmt.Sprintf("[detect] 变更文件 %d 个，受影响服务 %d/%d（base %s）\n",
		len(files), len(res), len(all), shortSHA(base)))
	return res, base, note
}

func (m *Manager) monoBuild(runID int64, e model.Environment, key string, svc manifestService, repoDir, version, image string, logs *strings.Builder) bool {
	stage := "build:" + key
	m.beginStage(runID, stage, logs)
	dockerfile := svc.Dockerfile
	if strings.TrimSpace(dockerfile) == "" {
		dockerfile = filepath.ToSlash(filepath.Join(svc.Dir, "Dockerfile"))
	}
	args := map[string]string{
		"APP_VERSION": version,
		"SERVICE":     key,
		"SERVICE_DIR": filepath.ToSlash(svc.Dir),
		"GIT_SHA":     strings.TrimPrefix(version, "sha-"),
	}
	for k, v := range svc.BuildArgs {
		args[k] = v
	}
	spec := runner.BuildSpec{
		Image:      image,
		ContextDir: repoDir,
		Dockerfile: dockerfile,
		Version:    version,
		BuildArgs:  args,
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(m.cfg.Runtime.CommandTimeoutSeconds)*time.Second)
	buildLog, err := m.runner.Build(ctx, spec)
	cancel()
	appendLog(logs, buildLog)
	if err != nil {
		m.failRun(runID, stage, logs.String(), fmt.Errorf("构建 %s 失败：%w", key, err), e, false)
		return false
	}
	m.upsertArtifact(runID, stage, model.ArtifactKindImage, key, image, "", 0, map[string]any{
		"service": key, "dockerfile": dockerfile, "build_context": filepath.ToSlash(svc.Dir), "image": image,
	})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"service": key, "image": image, "dockerfile": dockerfile,
	})
	return true
}

func (m *Manager) monoPush(runID int64, e model.Environment, key, image string, logs *strings.Builder) bool {
	stage := "push:" + key
	m.beginStage(runID, stage, logs)
	reg := m.cfg.Control.Registry
	if !reg.Enabled() {
		m.endStageWithOutputs(runID, model.StageStatusSkipped, "", logs.String(), map[string]any{
			"service": key, "skipped": true, "reason": "control.registry.url 未配置",
		})
		return true
	}
	pusher, ok := m.runner.(runner.Pusher)
	if !ok {
		m.failRun(runID, stage, logs.String(),
			fmt.Errorf("当前运行时不支持推送镜像，但已配置 control.registry.url"), e, false)
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(m.cfg.Runtime.CommandTimeoutSeconds)*time.Second)
	pushLog, err := pusher.Push(ctx, runner.PushSpec{Image: image, Username: reg.Username, Password: reg.Password})
	cancel()
	appendLog(logs, pushLog)
	if err != nil {
		m.failRun(runID, stage, logs.String(), fmt.Errorf("推送 %s 失败：%w", key, err), e, false)
		return false
	}
	digest, size := m.imageDigestWithTimeout(image)
	m.upsertArtifact(runID, stage, model.ArtifactKindImage, key, image, digest, size, map[string]any{
		"service": key, "registry": reg.URL, "project": reg.Project,
	})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"service": key, "image": image, "digest": digest, "size_bytes": size,
	})
	return true
}

func (m *Manager) monoDeploy(runID int64, p model.Pipeline, e model.Environment, key string, svc manifestService, version, image string, logs *strings.Builder) bool {
	stage := "deploy:" + key
	m.beginStage(runID, stage, logs)
	namespace := strings.TrimSpace(svc.Namespace)
	if namespace == "" {
		namespace = "fastarch-" + e.Code
	}
	workload := svc.workloadName(key)
	port := svc.Port
	if port <= 0 {
		port = p.ContainerPort
	}
	health := strings.TrimSpace(svc.Health)
	if health == "" {
		health = p.HealthPath
	}
	spec := runner.DeploySpec{
		ContainerName: workload,
		Image:         image,
		Namespace:     namespace,
		ContainerPort: port,
		HealthPath:    health,
		Version:       version,
		// 只换镜像：平台 Service 是多端口（http+grpc），由 deploy/*-app.yaml 维护。
		WorkloadOnly: true,
	}
	if m.cfg.Control.Registry.Enabled() {
		spec.ImagePullSecret = m.cfg.Control.Registry.PullSecret
	}
	spec.Replicas, spec.Env, spec.ResourcesJSON, spec.Labels = m.workloadExtras(namespace, workload)

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(m.cfg.Runtime.CommandTimeoutSeconds)*time.Second)
	deployLog, err := m.runner.Deploy(ctx, spec)
	cancel()
	appendLog(logs, deployLog)
	if err != nil {
		m.failRun(runID, stage, logs.String(), fmt.Errorf("部署 %s 失败：%w", key, err), e, false)
		return false
	}
	m.upsertArtifact(runID, stage, model.ArtifactKindDeployment, key, namespace+"/"+workload, "", 0, map[string]any{
		"service": key, "namespace": namespace, "workload": workload, "image": image,
	})
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"service": key, "namespace": namespace, "workload": workload, "image": image,
	})

	verifyStage := "verify:" + key
	m.beginStage(runID, verifyStage, logs)
	waiter, ok := m.runner.(runner.RolloutWaiter)
	if !ok {
		m.failRun(runID, verifyStage, logs.String(),
			fmt.Errorf("当前运行时无法等待 %s 就绪（缺少 RolloutWaiter）", key), e, false)
		return false
	}
	// 平台服务的 HTTP 探针常被鉴权拦（401）或没注册路由（404），
	// 对 monorepo 发布来说「Deployment 副本就绪」才是可靠的通过标准。
	werr := waiter.WaitRollout(context.Background(), spec)
	m.upsertArtifact(runID, verifyStage, model.ArtifactKindEndpoint, key, namespace+"/"+workload, "", 0, map[string]any{
		"service": key, "workload": workload, "ok": werr == nil, "error": errText(werr),
	})
	if werr != nil {
		werr = m.withWorkloadDiagnosis(werr, namespace, workload, logs)
		m.failRun(runID, verifyStage, logs.String(), fmt.Errorf("%s 就绪检查失败：%w", key, werr), e, false)
		return false
	}
	appendLog(logs, fmt.Sprintf("[verify] %s 副本已就绪（%s/%s）\n", key, namespace, workload))
	m.endStageWithOutputs(runID, model.StageStatusSucceeded, "", logs.String(), map[string]any{
		"service": key, "workload": workload, "ready": true,
	})
	return true
}

// lastSucceededCommit 取本流水线最近一次成功发布的提交，作为变更比较的 base。
func (m *Manager) lastSucceededCommit(pipelineID, runID int64) string {
	var sha string
	err := m.db.Table("t_run").
		Where("pipeline_id = ? AND status = ? AND id < ?", pipelineID, model.RunStatusSucceeded, runID).
		Order("id DESC").Limit(1).Pluck("commit_sha", &sha).Error
	if err != nil {
		return ""
	}
	return strings.TrimSpace(sha)
}

func (s manifestService) deployEnabled() bool {
	if s.Deploy == nil {
		return true
	}
	return *s.Deploy
}

func (s manifestService) workloadName(key string) string {
	if strings.TrimSpace(s.Workload) != "" {
		return strings.TrimSpace(s.Workload)
	}
	return key
}

func manifestRoot(manifest string) string {
	dir := filepath.ToSlash(filepath.Dir(manifest))
	if dir == "." || dir == "/" || dir == "" {
		return ""
	}
	return dir
}

// manifestMatches 判断改动文件是否落在某个目录下；根路径表示全仓库。
func manifestMatches(file string, dirs []string) bool {
	for _, d := range dirs {
		d = strings.Trim(strings.TrimSpace(d), "/")
		if d == "" {
			return true
		}
		if file == d || strings.HasPrefix(file, d+"/") {
			return true
		}
	}
	return false
}

// parseManifest 解析仓库里的服务清单（YAML）。
func parseManifest(raw string) (serviceManifest, error) {
	var mf serviceManifest
	if err := yaml.Unmarshal([]byte(raw), &mf); err != nil {
		return mf, err
	}
	return mf, nil
}

func gitOutput(repoDir string, args ...string) (string, error) {
	all := append([]string{"-C", repoDir}, args...)
	cmd := exec.Command("git", all...)
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func shortSHA(sha string) string {
	sha = strings.TrimPrefix(strings.TrimSpace(sha), "sha-")
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// monoImageRef 按清单里的镜像名补出可推送/可拉取的完整引用：
// 配置了镜像仓库时统一改写成 <registry>/<project>/<repo>，和单镜像模式一致。
func (m *Manager) monoImageRef(name, version string) string {
	base := name
	if ref := m.cfg.Control.Registry.RepoRef(name); ref != "" {
		base = ref
	}
	return tagImage(base, version)
}

// readRepoFile 读仓库内的相对路径文件，拒绝 .. 逃逸。
func readRepoFile(repoDir, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || strings.Contains(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("清单路径非法：%q", rel)
	}
	b, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(rel)))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// tagImage 给镜像名补版本标签；清单里已带 tag/digest 时以清单为准。
func tagImage(image, version string) string {
	image = strings.TrimSpace(image)
	if strings.Contains(image, "@") {
		return image
	}
	base := image
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		base = image[:i]
	}
	return base + ":" + version
}
