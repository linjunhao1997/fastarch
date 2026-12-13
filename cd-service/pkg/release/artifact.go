package release

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"cd-service/pkg/model"
	"cd-service/pkg/runtime/docker"
)

// upsertArtifact 按 run_id+kind+name 覆盖写入产物台账：
// 构建阶段先记镜像地址，推送阶段回填 digest 与大小，同一条记录被后续阶段补全。
func (m *Manager) upsertArtifact(runID int64, stage, kind, name, ref, digest string, size int64, meta map[string]any) {
	if m.db == nil {
		return
	}
	metaJSON := ""
	if len(meta) > 0 {
		if raw, err := json.Marshal(meta); err == nil {
			metaJSON = string(raw)
		}
	}
	now := time.Now()
	a := &model.Artifact{
		RunID: runID, Stage: stage, Kind: kind, Name: name,
		Ref: ref, Digest: digest, SizeBytes: size, MetaJSON: metaJSON,
		CreateTime: now, UpdateTime: now,
	}
	if err := m.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "run_id"}, {Name: "kind"}, {Name: "name"}},
		DoUpdates: clause.AssignmentColumns([]string{"stage", "ref", "digest", "size_bytes", "meta_json", "update_time"}),
	}).Create(a).Error; err != nil {
		log.Printf("WARN record artifact run=%d kind=%s name=%s: %v", runID, kind, name, err)
	}
}

// imageDigestWithTimeout 给 manifest 查询加硬超时：
// 仓库地址不可达时不能把发布线程一直挂在 running，产物里少个 digest 不影响发布结果。
func (m *Manager) imageDigestWithTimeout(image string) (string, int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.imageDigest(ctx, image)
}

// imageDigest 从 registry 的 manifest HEAD 拿内容 digest 与体积。
// 拿不到只记日志：产物里仍有镜像地址，发布流程不受影响。
func (m *Manager) imageDigest(ctx context.Context, image string) (string, int64) {
	reg := m.cfg.Control.Registry
	if !reg.Enabled() {
		return "", 0
	}
	host := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(reg.URL), "http://"), "/")
	name, tag := docker.SplitImageRef(image)
	repo := strings.TrimPrefix(name, host+"/")
	if repo == "" || repo == name {
		// 镜像不是本仓库的（例如没配 project 前缀），不去猜。
		return "", 0
	}
	if tag == "" {
		tag = "latest"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, fmt.Sprintf("http://%s/v2/%s/manifests/%s", host, repo, tag), nil)
	if err != nil {
		return "", 0
	}
	req.Header.Set("Accept", strings.Join([]string{
		"application/vnd.docker.distribution.manifest.v2+json",
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.docker.distribution.manifest.list.v2+json",
		"application/vnd.oci.image.index.v1+json",
	}, ", "))
	if reg.Username != "" {
		req.SetBasicAuth(reg.Username, reg.Password)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("WARN registry manifest head run image=%s: %v", image, err)
		return "", 0
	}
	defer func() { _, _ = io.Copy(io.Discard, resp.Body); _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		log.Printf("WARN registry manifest head image=%s status=%d", image, resp.StatusCode)
		return "", 0
	}
	size := int64(0)
	if resp.ContentLength > 0 {
		size = resp.ContentLength
	}
	return resp.Header.Get("Docker-Content-Digest"), size
}
