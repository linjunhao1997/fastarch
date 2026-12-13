package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	"sender-service/pkg/dispatch"
	"sender-service/pkg/model"
)

// Enqueuer 是投递队列的最小契约（dispatch.Client 实现）。
// 只暴露「排进主队列」「排进第 N 级延迟队列」「重试上限」三件事，
// 让 service 不直接依赖 AMQP，单测里可以塞个假队列。
type Enqueuer interface {
	MaxRetry() int
	Publish(ctx context.Context, recordID int64) error
	PublishRetry(ctx context.Context, recordID int64, tier int) error
}

// systemOperator 是后台 worker 写审计字段用的操作者：重试不是人点的，别伪装成某个账号。
const systemOperator = "system:worker"

// targetChannelsForSend 在 targetChannels 之外补一层「渠道确实存在」的校验：
// 异步投递时接口已经返回，渠道写错就只能在记录里看到失败，用户很难自己发现。
func targetChannelsForSend(ctx context.Context, s *MessageService, nsId int64, templateChannels []string, requested string) ([]string, error) {
	channels, err := targetChannels(templateChannels, requested)
	if err != nil {
		return nil, err
	}
	for _, code := range channels {
		if err := s.assertChannel(ctx, nsId, code); err != nil {
			return nil, err
		}
	}
	return channels, nil
}

// assertChannel 校验渠道可用：历史字典值按模拟投递放行，其余必须在渠道管理里存在且启用。
func (s *MessageService) assertChannel(ctx context.Context, nsId int64, code string) error {
	if _, legacy := model.LegacyChannels[code]; legacy {
		return nil
	}
	if _, _, err := s.findChannelByCode(ctx, nsId, code); err != nil {
		return err
	}
	return nil
}

// targetChannels 决定这次要发哪些渠道。
// 模板绑了渠道且调用方没指定 → 全部发（多选渠道的真实语义是广播，不是只发第一个）。
func targetChannels(templateChannels []string, requested string) ([]string, error) {
	if len(templateChannels) == 0 {
		if requested == "" {
			return []string{model.ChannelTypeTest}, nil
		}
		return []string{requested}, nil
	}
	if requested == "" {
		return templateChannels, nil
	}
	if !containsString(templateChannels, requested) {
		return nil, status.Errorf(codes.InvalidArgument,
			"渠道 %s 不在模板可用渠道内（可用：%s）", requested, strings.Join(templateChannels, "、"))
	}
	return []string{requested}, nil
}

// dedupeOf 把调用方的幂等键拼上渠道：同一个事件发到两个渠道是两条记录，
// 各自独立重试，不因为另一个渠道成功而被挡住。
func dedupeOf(base, channel string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	key := base + ":" + channel
	if r := []rune(key); len(r) > 128 {
		key = string(r[:128])
	}
	return key
}

// createRecord 落一条 pending 记录；带幂等键时先查后插，命中已有记录直接返回。
func (s *MessageService) createRecord(ctx context.Context, nsId int64, operator, templateCode, content, recipient,
	channel, dedupeKey string, now time.Time) (model.MessageRecord, bool, error) {
	if dedupeKey != "" {
		if exist, ok, err := s.findByDedupe(ctx, nsId, dedupeKey); err != nil {
			return model.MessageRecord{}, false, err
		} else if ok {
			return exist, false, nil
		}
	}
	record := model.MessageRecord{
		Id:            krand.NewID(),
		ApplicationId: s.applicationId,
		NamespaceId:   nsId,
		Recipient:     recipient,
		TemplateCode:  templateCode,
		Content:       content,
		Channel:       channel,
		SendStatus:    model.SendStatusPending,
		Version:       1,
		CreatedBy:     operator,
		UpdatedBy:     operator,
		CreateTime:    now,
		UpdateTime:    now,
	}
	if dedupeKey != "" {
		key := dedupeKey
		record.DedupeKey = &key
	}
	// 事务内只落库：投递属外部 IO，必须放在事务外（宪法 XIV 4.3）。
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Select(model.MessageRecordFields).Create(&record).Error
	}); err != nil {
		// 并发下唯一键冲突：读回那条已经存在的记录，按幂等命中处理。
		if dedupeKey != "" {
			if exist, ok, ferr := s.findByDedupe(ctx, nsId, dedupeKey); ferr == nil && ok {
				return exist, false, nil
			}
		}
		slog.Warn("create message record failed", "error", err)
		return model.MessageRecord{}, false, err
	}
	return record, true, nil
}

// reloadRecord 读回最新记录状态，读失败时由调用方退回内存里的副本。
func (s *MessageService) reloadRecord(ctx context.Context, id int64) (model.MessageRecord, bool) {
	var rec model.MessageRecord
	if err := s.db.WithContext(ctx).Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId, id).First(&rec).Error; err != nil {
		return model.MessageRecord{}, false
	}
	return rec, true
}

func (s *MessageService) findByDedupe(ctx context.Context, nsId int64, key string) (model.MessageRecord, bool, error) {	var rec model.MessageRecord
	err := s.db.WithContext(ctx).Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnNamespaceId, nsId).
		Where(model.MessageRecordColumnDedupeKey, key).
		Where(model.MessageRecordColumnIsDeleted, false).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.MessageRecord{}, false, nil
	}
	if err != nil {
		return model.MessageRecord{}, false, err
	}
	return rec, true, nil
}

// enqueueOrDeliver 把新记录送上投递路径：有队列就入队，没队列就当场同步投递。
func (s *MessageService) enqueueOrDeliver(ctx context.Context, rec model.MessageRecord) {
	if s.queue != nil {
		if err := s.queue.Publish(ctx, rec.Id); err != nil {
			// 入队失败不报错给调用方：记录已经是 pending，补偿扫描会在 1 分钟内重排。
			slog.Warn("enqueue message failed; sweep will retry", "record_id", rec.Id, "error", err)
		}
		return
	}
	// 请求可能已经返回，同步投递要用不受取消影响的 ctx。
	if _, err := s.Deliver(context.WithoutCancel(ctx), rec.Id); err != nil {
		slog.Warn("deliver message failed", "record_id", rec.Id, "error", err)
	}
}

// Deliver 真正投递一条记录（worker 调用）。返回下一次重试层级，-1 表示到此为止。
// 幂等：已经是 sent 的记录直接跳过，队列重复投递不会重复发消息。
func (s *MessageService) Deliver(ctx context.Context, recordID int64) (int, error) {
	var rec model.MessageRecord
	if err := s.db.WithContext(ctx).Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId, recordID).
		Where(model.MessageRecordColumnIsDeleted, false).
		First(&rec).Error; err != nil {
		// 记录不存在或已删除：重试没有意义，但不能只写一行日志——
		// 队列里残留的脏消息要在控制台留痕，否则谁也不知道它来过。
		s.RecordDead(ctx, dispatch.DeadMessage{
			RecordID: recordID,
			Reason:   model.DeadReasonRecordMissing,
			Error:    "队列中的发送记录不存在或已删除",
		})
		return -1, nil
	}
	if rec.SendStatus == model.SendStatusSent {
		return -1, nil
	}
	ch, found, err := s.findChannelByCode(ctx, rec.NamespaceId, rec.Channel)
	if err != nil {
		// 渠道不存在/已停用：重试也不会变好，直接终态失败，等人在控制台改配置后手动重发。
		return -1, s.markFailed(ctx, rec, err.Error())
	}
	if !found {
		// 历史字典值（email/sms/im/test）按模拟投递处理，保持老调用方可用。
		return -1, s.markSent(ctx, rec)
	}
	if _, deliverable := model.DeliverableChannelTypes[ch.Type]; !deliverable {
		return -1, s.markSent(ctx, rec)
	}
	if derr := deliverWebhook(ctx, ch, rec.Content, rec.Recipient); derr != nil {
		return s.markFailure(ctx, rec, derr)
	}
	return -1, s.markSent(ctx, rec)
}

func (s *MessageService) markSent(ctx context.Context, rec model.MessageRecord) error {
	now := time.Now()
	slog.Info("deliver message", "domain", "sender-service", "record_id", rec.Id,
		"channel", rec.Channel, "status", model.SendStatusSent)
	return s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, rec.Id).
		Updates(map[string]any{
			model.MessageRecordColumnSendStatus:   model.SendStatusSent,
			model.MessageRecordColumnFailReason:   "",
			model.MessageRecordColumnNextRetryAt:  nil,
			model.MessageRecordColumnVersion:      rec.Version + 1,
			model.MessageRecordColumnUpdatedBy:    auditOf(rec),
			model.MessageRecordColumnUpdateTime:   now,
		}).Error
}

// markFailure 记录一次可重试的失败：没到上限就排进下一级延迟队列，到了就停在 failed。
func (s *MessageService) markFailure(ctx context.Context, rec model.MessageRecord, cause error) (int, error) {
	msg := clipString(cause.Error(), 500)
	retry := rec.RetryCount + 1
	maxRetry := 0
	if s.queue != nil {
		maxRetry = s.queue.MaxRetry()
	}
	tier := -1
	var next any
	if retry <= maxRetry {
		tier = retry - 1
		next = time.Now().Add(dispatch.DelayOf(tier))
	}
	status := model.SendStatusFailed
	if tier >= 0 {
		status = model.SendStatusRetrying
	}
	slog.Warn("deliver message failed", "domain", "sender-service", "record_id", rec.Id,
		"channel", rec.Channel, "retry", retry, "status", status, "error", msg)
	if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, rec.Id).
		Updates(map[string]any{
			model.MessageRecordColumnSendStatus:  status,
			model.MessageRecordColumnFailReason:  msg,
			model.MessageRecordColumnLastError:   msg,
			model.MessageRecordColumnRetryCount:  retry,
			model.MessageRecordColumnNextRetryAt: next,
			model.MessageRecordColumnVersion:     rec.Version + 1,
			model.MessageRecordColumnUpdatedBy:   auditOf(rec),
			model.MessageRecordColumnUpdateTime:  time.Now(),
		}).Error; err != nil {
		return -1, err
	}
	// 自动重试到这里就没有下一次了：落一条异常，控制台上能看见、能一键重投。
	if tier < 0 {
		rec.RetryCount = retry
		s.recordDeadOfRecord(ctx, rec, model.DeadReasonRetryExhausted, msg)
	}
	return tier, cause
}

// auditOf 决定状态翻转时的 updated_by：记录本来有发起人就保留发起人，
// 系统内部的自动重试只在记录没有发起人时才署名 system:worker。
func auditOf(rec model.MessageRecord) string {
	if strings.TrimSpace(rec.UpdatedBy) != "" {
		return rec.UpdatedBy
	}
	return systemOperator
}

// markFailed 是终态失败：不再自动重试，等人工在控制台重发。
func (s *MessageService) markFailed(ctx context.Context, rec model.MessageRecord, reason string) error {
	msg := clipString(reason, 500)
	slog.Warn("deliver message terminal", "domain", "sender-service", "record_id", rec.Id, "error", msg)
	if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, rec.Id).
		Updates(map[string]any{
			model.MessageRecordColumnSendStatus:  model.SendStatusFailed,
			model.MessageRecordColumnFailReason:  msg,
			model.MessageRecordColumnLastError:   msg,
			model.MessageRecordColumnNextRetryAt: nil,
			model.MessageRecordColumnVersion:     rec.Version + 1,
			model.MessageRecordColumnUpdatedBy:   auditOf(rec),
			model.MessageRecordColumnUpdateTime:  time.Now(),
		}).Error; err != nil {
		return err
	}
	// 渠道不可用属于「改配置前不可能成功」：记录停在 failed，同时进异常台账等人处理。
	s.recordDeadOfRecord(ctx, rec, model.DeadReasonChannelUnavailable, msg)
	return nil
}

// DueRecordIDs 找出「该发但队列里没有」的记录：补偿扫描用。
// 只挑 60 秒没动过的，避免和正常入队/投递中的记录抢同一条。
func (s *MessageService) DueRecordIDs(ctx context.Context, limit int) ([]int64, error) {
	if limit <= 0 {
		limit = 100
	}
	now := time.Now()
	var rows []model.MessageRecord
	if err := s.db.WithContext(ctx).Select(model.MessageRecordColumnId).
		Where(model.MessageRecordColumnIsDeleted, false).
		Where(model.MessageRecordColumnSendStatus+" IN ?", []string{model.SendStatusPending, model.SendStatusRetrying}).
		Where("("+model.MessageRecordColumnNextRetryAt+" IS NULL OR "+model.MessageRecordColumnNextRetryAt+" <= ?)", now).
		Where(model.MessageRecordColumnUpdateTime+" <= ?", now.Add(-60*time.Second)).
		Order(model.MessageRecordColumnId + " ASC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.Id)
	}
	return ids, nil
}

// ResendMessage 手动重发一条终态失败的记录：重置重试计数后重新排队。
// 已发送或仍在队列里的记录不允许重发，避免刷屏。
func (s *MessageService) ResendMessage(ctx context.Context, req *common_v1.GetRequest) (*sender_v1.MessageRecord, error) {
	nsId := dataNamespaceId(ctx, 1)
	operator := operatorFromContext(ctx)
	var rec model.MessageRecord
	if err := s.db.WithContext(ctx).Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId, req.Id).
		Where(model.MessageRecordColumnNamespaceId, nsId).
		Where(model.MessageRecordColumnIsDeleted, false).
		First(&rec).Error; err != nil {
		return nil, translateNotFound(err, ErrMessageNotFound)
	}
	if rec.SendStatus != model.SendStatusFailed {
		return nil, status.Errorf(codes.FailedPrecondition,
			"只有失败的记录可以重发（当前 %s）", rec.SendStatus)
	}
	now := time.Now()
	if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, rec.Id).
		Updates(map[string]any{
			model.MessageRecordColumnSendStatus:   model.SendStatusPending,
			model.MessageRecordColumnFailReason:   "",
			model.MessageRecordColumnRetryCount:   0,
			model.MessageRecordColumnNextRetryAt:  nil,
			model.MessageRecordColumnVersion:      rec.Version + 1,
			model.MessageRecordColumnUpdatedBy:    operator,
			model.MessageRecordColumnUpdateTime:   now,
		}).Error; err != nil {
		return nil, err
	}
	rec.SendStatus = model.SendStatusPending
	rec.RetryCount = 0
	rec.NextRetryAt = nil
	rec.FailReason = ""
	rec.Version++
	rec.UpdateTime = now
	rec.UpdatedBy = operator
	s.enqueueOrDeliver(ctx, rec)
	return s.messageRecordToPb(ctx, rec), nil
}
