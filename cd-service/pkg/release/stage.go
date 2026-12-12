package release

import (
	"encoding/json"
	"log"
	"strings"
	"time"

	"cd-service/pkg/model"
)

// beginStage 记录一次阶段开始：写入阶段行并把 run.stage 推进到该阶段。
// 日志按偏移量切片，阶段日志只保留本阶段新增部分，避免整份日志重复落库。
func (m *Manager) beginStage(runID int64, name string, logs *strings.Builder) {
	now := time.Now()
	offset := 0
	if logs != nil {
		offset = logs.Len()
	}
	var maxSeq int
	if err := m.db.Model(&model.RunStage{}).Where("run_id = ?", runID).
		Select("COALESCE(MAX(seq),0)").Scan(&maxSeq).Error; err != nil {
		log.Printf("WARN next stage seq run=%d: %v", runID, err)
	}
	st := model.RunStage{
		RunID:      runID,
		Seq:        maxSeq + 1,
		Name:       name,
		Status:     model.StageStatusRunning,
		StartedAt:  &now,
		CreateTime: now,
		UpdateTime: now,
	}
	if err := m.db.Create(&st).Error; err != nil {
		log.Printf("WARN create run stage run=%d stage=%s: %v", runID, name, err)
		return
	}
	m.mu.Lock()
	m.stageIDs[runID] = st.ID
	m.stageOffsets[runID] = offset
	m.mu.Unlock()
	m.patchRun(runID, map[string]any{"stage": name, "update_time": now})
}

// endStage 关闭当前阶段：按开始偏移切出本阶段日志，写入状态/错误/结束时间。
func (m *Manager) endStage(runID int64, status, errMsg, fullLog string) {
	m.endStageWithOutputs(runID, status, errMsg, fullLog, nil)
}

// endStageWithOutputs 在关闭阶段时顺带落一份结构化产出（阶段自己的证据摘要），
// 控制台不用解析日志就能看到「提交、镜像、部署目标、校验结果」。
func (m *Manager) endStageWithOutputs(runID int64, status, errMsg, fullLog string, outputs map[string]any) {
	m.mu.Lock()
	id := m.stageIDs[runID]
	offset := m.stageOffsets[runID]
	delete(m.stageIDs, runID)
	delete(m.stageOffsets, runID)
	m.mu.Unlock()
	if id == 0 {
		return
	}
	stageLog := ""
	if offset >= 0 && offset < len(fullLog) {
		stageLog = capLog(fullLog[offset:])
	}
	updates := map[string]any{
		"status":      status,
		"log":         stageLog,
		"error":       errMsg,
		"finished_at": time.Now(),
		"update_time": time.Now(),
	}
	if len(outputs) > 0 {
		if raw, err := json.Marshal(outputs); err == nil {
			updates["outputs_json"] = string(raw)
		}
	}
	if err := m.db.Model(&model.RunStage{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		log.Printf("WARN close run stage run=%d id=%d: %v", runID, id, err)
	}
}

// failInterruptedStages 把重启前仍处于 running 的阶段统一标记为失败。
func (m *Manager) failInterruptedStages(now time.Time) {
	res := m.db.Model(&model.RunStage{}).Where("status = ?", model.StageStatusRunning).
		Updates(map[string]any{
			"status":      model.StageStatusFailed,
			"error":       "interrupted by platform restart",
			"finished_at": now,
			"update_time": now,
		})
	if res.Error != nil {
		log.Printf("WARN recover interrupted stages: %v", res.Error)
	}
}
