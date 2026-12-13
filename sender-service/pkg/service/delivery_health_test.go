package service

import (
	"context"
	"strconv"
	"testing"
	"time"

	sender_v1 "github.com/linjunhao1997/idl/pb/sender"

	"sender-service/pkg/dispatch"
	"sender-service/pkg/model"
)

// TestDeliveryHealthReportsSnapshot：队列不可观测要如实标出来（同步/无观测能力时 queue_available=false），
// 记录计数与异常待处理量要能反映真实状态。
func TestDeliveryHealthReportsSnapshot(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	// fakeQueue 没有 Inspect：模拟「有队列但不可观测」，看板必须能区分「不可观测」与「健康」。
	svc.UseQueue(&fakeQueue{})
	seedChannel(t, svc, "hook-health", "http://127.0.0.1:1/unreachable")

	rec, err := svc.SendMessage(context.Background(), &sender_v1.SendMessageRequest{
		Recipient: "ops", Content: "boom", Channel: "hook-health", DedupeKey: "health-1",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	recordID, err := strconv.ParseInt(rec.Id, 10, 64)
	if err != nil {
		t.Fatalf("record id: %v", err)
	}
	for i := 0; i <= svc.queue.MaxRetry(); i++ {
		if _, err := svc.Deliver(context.Background(), recordID); err != nil {
			t.Logf("deliver #%d: %v", i, err)
		}
	}

	health := svc.DeliveryHealthOf(context.Background())
	if health.QueueAvailable {
		t.Fatalf("queue should be reported as unavailable without an inspector")
	}
	if health.QueueError == "" {
		t.Fatalf("queue error should explain why it is unobservable")
	}
	if health.Failed != 1 {
		t.Fatalf("failed=%d want 1", health.Failed)
	}
	if health.DeadNew != 1 {
		t.Fatalf("dead_new=%d want 1", health.DeadNew)
	}
}

// TestDeliveryHealthExcludesAlertRecords：告警记录本身也是发送记录，
// 算进「滞留/失败」会让告警自我放大，必须按 alert: 前缀排除。
func TestDeliveryHealthExcludesAlertRecords(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	svc.UseQueue(&fakeQueue{})

	for _, key := range []string{"alert:dead_letter:1", "normal-1"} {
		if _, err := svc.SendMessage(context.Background(), &sender_v1.SendMessageRequest{
			Recipient: "ops", Content: "x", Channel: "test", DedupeKey: key,
		}); err != nil {
			t.Fatalf("send %s: %v", key, err)
		}
	}
	health := svc.DeliveryHealthOf(context.Background())
	if health.Pending != 1 {
		t.Fatalf("pending=%d want 1 (alert record must be excluded)", health.Pending)
	}
}

// TestDeliveryAlertDeduplicatesWithinBucket：同一时间桶内重复巡检只落一条告警记录，
// 进程重启补齐也不会刷屏。
func TestDeliveryAlertDeduplicatesWithinBucket(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	svc.UseQueue(&fakeQueue{})

	cfg := AlertConfig{Enabled: true, Channel: "test", Recipient: "ops", Cooldown: 10 * time.Minute}
	svc.raiseDeliveryAlert(context.Background(), cfg, time.Unix(1000, 0), "dead_letter", "3 条待处理")
	svc.raiseDeliveryAlert(context.Background(), cfg, time.Unix(1100, 0), "dead_letter", "3 条待处理")

	var count int64
	if err := db.Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnDedupeKey + " LIKE 'alert:%'").
		Count(&count).Error; err != nil {
		t.Fatalf("count alert records: %v", err)
	}
	if count != 1 {
		t.Fatalf("alert records=%d want 1 (dedupe within the same bucket)", count)
	}
}

// TestMainQueueStatAndAlertConfigDefaults：队列识别走名字后缀；缺配置时用安全默认值。
func TestMainQueueStatAndAlertConfigDefaults(t *testing.T) {
	queues := []dispatch.QueueStat{
		{Name: "fastarch.sender.retry.0", Messages: 2, Consumers: 0},
		{Name: "fastarch.sender.dispatch", Messages: 7, Consumers: 1},
	}
	name, depth, ok := mainQueueStat(queues)
	if !ok || name != "fastarch.sender.dispatch" || depth != 7 {
		t.Fatalf("main queue=%s depth=%d ok=%v", name, depth, ok)
	}
	cfg := AlertConfig{Enabled: true}.normalized()
	if cfg.Interval != time.Minute || cfg.Cooldown != 10*time.Minute ||
		cfg.QueueDepthThreshold != 50 || cfg.PendingTimeout != 5*time.Minute || cfg.Channel != "feishu" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}
