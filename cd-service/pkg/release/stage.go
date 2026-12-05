package release

import (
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
	st := model.RunStage{
		RunID:      runID,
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
	now := time.Now()
	if err := m.db.Model(&model.RunStage{}).Where("id = ?", id).Updates(map[string]any{
		"status":      status,
		"log":         stageLog,
		"error":       errMsg,
		"finished_at": now,
		"update_time": now,
	}).Error; err != nil {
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
