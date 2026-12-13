package service

import (
	"context"
	"log/slog"
	"time"

	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	"sender-service/pkg/dispatch"
	"sender-service/pkg/model"
)

// QueueInspector 是投递队列的可观测能力（dispatch.Client 实现）。
// 单独抽成接口：同步投递模式（无队列）不实现它，健康快照照样可用，
// 只是把「不可观测」如实标出来（queue_available=false + 原因）。
type QueueInspector interface {
	Inspect() ([]dispatch.QueueStat, error)
}

// alertTemplateCode 是告警消息专用模板 code。健康统计与巡检都按它排除自己：
// 一条发不出去的告警会变成新的失败记录、甚至新的死信，若不排除就会自激成告警风暴。
const alertTemplateCode = "alert_delivery"

// alertDedupePrefix 是告警去重键前缀（alert:<kind>:<时间桶>）。
const alertDedupePrefix = "alert:"

// DeliveryHealth 是投递链路的运行快照（pb 组装前的领域结构）。
type DeliveryHealth struct {
	QueueAvailable       bool
	QueueError           string
	Queues               []dispatch.QueueStat
	Pending              int64
	Retrying             int64
	Failed               int64
	DeadNew              int64
	OldestPendingSeconds int64
}

// DeliveryHealthOf 采集一次投递快照：
// 队列部分来自 broker（passive 查询，不消费消息），记录部分来自 t_message_record，
// 异常部分来自 t_message_deadletter。告警自身的记录不计入，避免自激。
func (s *MessageService) DeliveryHealthOf(ctx context.Context) DeliveryHealth {
	health := DeliveryHealth{QueueError: "未启用投递队列（同步投递模式）"}
	if s.queue != nil {
		if inspector, ok := s.queue.(QueueInspector); ok {
			stats, err := inspector.Inspect()
			if err != nil {
				health.QueueError = clipString(err.Error(), 300)
				slog.Warn("delivery health inspect queue failed", "error", err)
			} else {
				health.QueueAvailable = true
				health.QueueError = ""
				health.Queues = stats
			}
		} else {
			health.QueueError = "投递队列不支持运行时观测"
		}
	}

	nsId := dataNamespaceId(ctx, 1)
	// 排除告警记录：它们本身也是发送记录，算进去会让「滞留」「失败」指标自我放大。
	notAlert := "(" + model.MessageRecordColumnDedupeKey + " IS NULL OR " +
		model.MessageRecordColumnDedupeKey + " NOT LIKE ?)"
	cardinal := func() *gorm.DB {
		return s.db.WithContext(ctx).
			Model(&model.MessageRecord{}).
			Where(model.MessageRecordColumnNamespaceId, nsId).
			Where(model.MessageRecordColumnIsDeleted, false).
			Where(notAlert, alertDedupePrefix+"%")
	}
	var totals []struct {
		SendStatus string `gorm:"column:send_status"`
		Cnt        int64  `gorm:"column:cnt"`
	}
	if err := cardinal().
		Select(model.MessageRecordColumnSendStatus + " AS send_status, COUNT(*) AS cnt").
		Group(model.MessageRecordColumnSendStatus).
		Scan(&totals).Error; err != nil {
		slog.Warn("delivery health count records failed", "error", err)
	}
	for _, row := range totals {
		switch row.SendStatus {
		case model.SendStatusPending:
			health.Pending = row.Cnt
		case model.SendStatusRetrying:
			health.Retrying = row.Cnt
		case model.SendStatusFailed:
			health.Failed = row.Cnt
		}
	}

	var oldest struct {
		MinTime *time.Time `gorm:"column:min_time"`
	}
	if err := cardinal().
		Where(model.MessageRecordColumnSendStatus+" IN ?", []string{model.SendStatusPending, model.SendStatusRetrying}).
		Select("MIN(" + model.MessageRecordColumnUpdateTime + ") AS min_time").
		Scan(&oldest).Error; err != nil {
		slog.Warn("delivery health oldest pending failed", "error", err)
	}
	if oldest.MinTime != nil {
		if seconds := int64(time.Since(*oldest.MinTime).Seconds()); seconds > 0 {
			health.OldestPendingSeconds = seconds
		}
	}

	if err := s.db.WithContext(ctx).
		Model(&model.MessageDeadLetter{}).
		Where(model.MessageDeadLetterColumnNamespaceId, nsId).
		Where(model.MessageDeadLetterColumnIsDeleted, false).
		Where(model.MessageDeadLetterColumnStatus, model.DeadStatusNew).
		Where("("+model.MessageDeadLetterColumnTemplateCode+" = '' OR "+
			model.MessageDeadLetterColumnTemplateCode+" <> ?)", alertTemplateCode).
		Count(&health.DeadNew).Error; err != nil {
		slog.Warn("delivery health count dead letters failed", "error", err)
	}
	return health
}

// GetDeliveryHealth 是控制台看板/巡检用的只读接口。
func (s *MessageService) GetDeliveryHealth(ctx context.Context, _ *emptypb.Empty) (*sender_v1.DeliveryHealth, error) {
	health := s.DeliveryHealthOf(ctx)
	out := &sender_v1.DeliveryHealth{
		QueueAvailable:       health.QueueAvailable,
		QueueError:           health.QueueError,
		Pending:              int32(health.Pending),
		Retrying:             int32(health.Retrying),
		Failed:               int32(health.Failed),
		DeadNew:              int32(health.DeadNew),
		OldestPendingSeconds: int32(health.OldestPendingSeconds),
		CheckedAt:            timestamppb.New(time.Now()),
	}
	for _, q := range health.Queues {
		out.Queues = append(out.Queues, &sender_v1.QueueStat{
			Name:      q.Name,
			Messages:  int32(q.Messages),
			Consumers: int32(q.Consumers),
		})
	}
	return out, nil
}
