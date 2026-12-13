package service

import (
	"context"
	"net/http"
	"net/http/httptest"

	"testing"
	"time"

	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sender-service/pkg/model"
)

// fakeQueue 记录入队与重试调度，替代真实 RabbitMQ。
type fakeQueue struct {
	published []int64
	retried   []int
	tiers     []int
	maxRetry  int
}

func (f *fakeQueue) MaxRetry() int {
	if f.maxRetry <= 0 {
		return 4
	}
	return f.maxRetry
}

func (f *fakeQueue) Publish(_ context.Context, id int64) error {
	f.published = append(f.published, id)
	return nil
}

func (f *fakeQueue) PublishRetry(_ context.Context, id int64, tier int) error {
	f.retried = append(f.retried, int(id))
	f.tiers = append(f.tiers, tier)
	return nil
}

// seedSeq 给测试里造的渠道分配互不重复的主键（sqlite 的内存库每次测试都是新库）。
var seedSeq int64

// seedChannel 建一条启用中的 webhook 渠道，地址指向测试服务器。
func seedChannel(t *testing.T, svc *MessageService, code, url string) {
	t.Helper()
	seedSeq++
	now := time.Now()
	if err := svc.db.Create(&model.MessageChannel{
		Id: 900 + seedSeq, ApplicationId: testApplicationId, NamespaceId: 1,
		Code: code, Name: code, Type: model.ChannelTypeWebhook, WebhookUrl: url, Enabled: true,
		Version: 1, CreatedBy: "seed", UpdatedBy: "seed", CreateTime: now, UpdateTime: now,
	}).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
}

// seedTemplate 建模板并按顺序绑定渠道。
func seedTemplate(t *testing.T, svc *MessageService, code, content string, channels ...string) {
	t.Helper()
	now := time.Now()
	tpl := model.MessageTemplate{
		Id: 800, ApplicationId: testApplicationId, NamespaceId: 1, Code: code, Name: code,
		Content: content, Version: 1, CreatedBy: "seed", UpdatedBy: "seed", CreateTime: now, UpdateTime: now,
	}
	if err := svc.db.Create(&tpl).Error; err != nil {
		t.Fatalf("seed template: %v", err)
	}
	for i, ch := range channels {
		if err := svc.db.Create(&model.MessageTemplateChannel{
			TemplateId: tpl.Id, ChannelCode: ch, Sort: i, CreateTime: now,
		}).Error; err != nil {
			t.Fatalf("seed template channel: %v", err)
		}
	}
}

func countRecords(t *testing.T, svc *MessageService) int64 {
	t.Helper()
	var n int64
	if err := svc.db.Model(&model.MessageRecord{}).Count(&n).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// TestSendMessageDedupesByKey：同一幂等键重复提交只有一条记录、只入队一次。
func TestSendMessageDedupesByKey(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	q := &fakeQueue{}
	svc.UseQueue(q)

	req := &sender_v1.SendMessageRequest{
		Recipient: "ops", Content: "deploy failed", Channel: "ops-hook", DedupeKey: "cd-run-1-cd_release_failed",
	}
	seedChannel(t, svc, "ops-hook", "http://127.0.0.1:1/unreachable")
	first, err := svc.SendMessage(operatorCtx(7), req)
	if err != nil {
		t.Fatalf("first send: %v", err)
	}
	second, err := svc.SendMessage(operatorCtx(7), req)
	if err != nil {
		t.Fatalf("second send: %v", err)
	}
	if first.Id != second.Id {
		t.Fatalf("dedupe missed: %s vs %s", first.Id, second.Id)
	}
	if n := countRecords(t, svc); n != 1 {
		t.Fatalf("records=%d want 1", n)
	}
	if len(q.published) != 1 {
		t.Fatalf("enqueued=%d want 1", len(q.published))
	}
}

// TestSendMessageFansOutToAllTemplateChannels：模板绑两个渠道且未指定渠道 → 每个渠道一条记录、各自入队。
func TestSendMessageFansOutToAllTemplateChannels(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	q := &fakeQueue{}
	svc.UseQueue(q)
	seedTemplate(t, svc, "tpl-fanout", "发布失败：{version}", "hook-a", "hook-b")
	seedChannel(t, svc, "hook-a", "http://127.0.0.1:1/a")
	seedChannel(t, svc, "hook-b", "http://127.0.0.1:1/b")

	if _, err := svc.SendMessage(operatorCtx(7), &sender_v1.SendMessageRequest{
		Recipient: "ops", TemplateCode: "tpl-fanout",
		Variables: map[string]string{"version": "1.0.0"}, DedupeKey: "cd-run-2",
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	var records []model.MessageRecord
	if err := svc.db.Order("channel ASC").Find(&records).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("records=%d want 2", len(records))
	}
	if records[0].Channel != "hook-a" || records[1].Channel != "hook-b" {
		t.Fatalf("channels=%s,%s", records[0].Channel, records[1].Channel)
	}
	if len(q.published) != 2 {
		t.Fatalf("enqueued=%d want 2", len(q.published))
	}
	// 幂等键按渠道拆开，两个渠道各自独立重试。
	if records[0].DedupeKey == nil || *records[0].DedupeKey != "cd-run-2:hook-a" {
		t.Fatalf("dedupe key=%v", records[0].DedupeKey)
	}
}

// TestSendMessageRejectsTemplateWithoutChannel：模板存在但没绑渠道时直接报错。
// 不能悄悄退化成 test 模拟投递——那会留下「已发送」记录但消息根本没发出去。
func TestSendMessageRejectsTemplateWithoutChannel(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	q := &fakeQueue{}
	svc.UseQueue(q)
	seedTemplate(t, svc, "tpl-no-channel", "发布失败：{version}")

	_, err := svc.SendMessage(operatorCtx(7), &sender_v1.SendMessageRequest{
		Recipient:    "ops",
		TemplateCode: "tpl-no-channel",
		Variables:    map[string]string{"version": "1.0.0"},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("err=%v want FailedPrecondition", err)
	}
	if n := countRecords(t, svc); n != 0 {
		t.Fatalf("records=%d want 0", n)
	}
	if len(q.published) != 0 {
		t.Fatalf("enqueued=%d want 0", len(q.published))
	}
}

// TestDeliverRetriesThenStops：投递失败先排延迟重试，次数耗尽后停在 failed。
func TestDeliverRetriesThenStops(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	q := &fakeQueue{maxRetry: 2}
	svc.UseQueue(q)

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()
	seedChannel(t, svc, "hook-bad", bad.URL)

	rec, _, err := svc.createRecord(context.Background(), 1, "tester", "", "boom", "ops", "hook-bad", "", time.Now())
	if err != nil {
		t.Fatalf("create record: %v", err)
	}

	tier, derr := svc.Deliver(context.Background(), rec.Id)
	if derr == nil || tier != 0 {
		t.Fatalf("first deliver tier=%d err=%v want tier 0 + error", tier, derr)
	}
	var got model.MessageRecord
	db.First(&got, rec.Id)
	if got.SendStatus != model.SendStatusRetrying || got.RetryCount != 1 || got.NextRetryAt == nil {
		t.Fatalf("after first failure: status=%s retry=%d next=%v", got.SendStatus, got.RetryCount, got.NextRetryAt)
	}
	if got.LastError == "" {
		t.Fatalf("last_error should keep failure reason")
	}

	// 再失败一次即耗尽（maxRetry=2）。
	if tier, _ = svc.Deliver(context.Background(), rec.Id); tier != 1 {
		t.Fatalf("second deliver tier=%d want 1", tier)
	}
	if tier, _ = svc.Deliver(context.Background(), rec.Id); tier != -1 {
		t.Fatalf("third deliver tier=%d want -1（耗尽）", tier)
	}
	db.First(&got, rec.Id)
	if got.SendStatus != model.SendStatusFailed || got.RetryCount != 3 {
		t.Fatalf("terminal: status=%s retry=%d want failed/3", got.SendStatus, got.RetryCount)
	}
}

// TestDeliverIsIdempotentOnceSent：已发送的记录再被消费直接跳过，不重复投递。
func TestDeliverIsIdempotentOnceSent(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	hits := 0
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer good.Close()
	seedChannel(t, svc, "hook-good", good.URL)

	rec, _, err := svc.createRecord(context.Background(), 1, "tester", "", "hi", "ops", "hook-good", "", time.Now())
	if err != nil {
		t.Fatalf("create record: %v", err)
	}
	if tier, err := svc.Deliver(context.Background(), rec.Id); tier != -1 || err != nil {
		t.Fatalf("deliver: tier=%d err=%v", tier, err)
	}
	if tier, err := svc.Deliver(context.Background(), rec.Id); tier != -1 || err != nil {
		t.Fatalf("deliver again: tier=%d err=%v", tier, err)
	}
	if hits != 1 {
		t.Fatalf("webhook hits=%d want 1（重复消费不能再发）", hits)
	}
}

// TestResendMessageRequeuesFailedRecord：只有失败记录可重发，重发会重置计数并重新入队。
func TestResendMessageRequeuesFailedRecord(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	q := &fakeQueue{}
	svc.UseQueue(q)

	rec, _, err := svc.createRecord(context.Background(), 1, "tester", "", "hi", "ops", "missing-hook", "", time.Now())
	if err != nil {
		t.Fatalf("create record: %v", err)
	}
	// 渠道不存在 → 终态失败。
	if tier, _ := svc.Deliver(context.Background(), rec.Id); tier != -1 {
		t.Fatalf("deliver tier=%d want -1", tier)
	}
	if _, err := svc.ResendMessage(operatorCtx(7), &common_v1.GetRequest{Id: rec.Id}); err != nil {
		t.Fatalf("resend: %v", err)
	}
	var got model.MessageRecord
	db.First(&got, rec.Id)
	if got.SendStatus != model.SendStatusPending || got.RetryCount != 0 {
		t.Fatalf("after resend: status=%s retry=%d", got.SendStatus, got.RetryCount)
	}
	if len(q.published) != 1 {
		t.Fatalf("enqueued=%d want 1", len(q.published))
	}
}
