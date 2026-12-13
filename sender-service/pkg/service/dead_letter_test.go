package service

import (
	"context"
	"strconv"
	"testing"

	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sender-service/pkg/dispatch"
	"sender-service/pkg/model"
)

// TestRetryExhaustedCreatesDeadLetter：自动重试耗尽的记录要落进异常台账，
// 否则控制台上只剩一条 failed，说不清「已经没人再试了」。
func TestRetryExhaustedCreatesDeadLetter(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	svc.UseQueue(&fakeQueue{})
	seedChannel(t, svc, "hook-dead", "http://127.0.0.1:1/unreachable")

	rec, err := svc.SendMessage(operatorCtx(7), &sender_v1.SendMessageRequest{
		Recipient: "ops", Content: "deploy failed", Channel: "hook-dead", DedupeKey: "cd-run-dead-1",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	recordID, err := strconv.ParseInt(rec.Id, 10, 64)
	if err != nil {
		t.Fatalf("record id: %v", err)
	}
	// 第一次投递 + maxRetry 次自动重试，最后一次返回 -1 表示到此为止。
	// 中途返回的 err 是「这次没投出去、已排进下一级延迟队列」，属于预期。
	for i := 0; i <= svc.queue.MaxRetry(); i++ {
		if _, err := svc.Deliver(context.Background(), recordID); err != nil {
			t.Logf("deliver #%d: %v", i, err)
		}
	}

	var dead model.MessageDeadLetter
	if err := db.Where(model.MessageDeadLetterColumnRecordId+" = ?", recordID).First(&dead).Error; err != nil {
		t.Fatalf("dead letter not recorded: %v", err)
	}
	if dead.Reason != model.DeadReasonRetryExhausted {
		t.Fatalf("reason=%s want %s", dead.Reason, model.DeadReasonRetryExhausted)
	}
	if dead.Status != model.DeadStatusNew || dead.RetryCount == 0 {
		t.Fatalf("status=%s retry=%d", dead.Status, dead.RetryCount)
	}

	// 重投：记录回到 pending、异常置 requeued。
	out, err := svc.RequeueDeadLetter(operatorCtx(7), &common_v1.GetRequest{Id: dead.Id})
	if err != nil {
		t.Fatalf("requeue: %v", err)
	}
	if out.Status != model.DeadStatusRequeued {
		t.Fatalf("status=%s want requeued", out.Status)
	}
	var after model.MessageRecord
	if err := db.Where(model.MessageRecordColumnId, recordID).First(&after).Error; err != nil {
		t.Fatalf("reload record: %v", err)
	}
	if after.SendStatus != model.SendStatusPending || after.RetryCount != 0 {
		t.Fatalf("record status=%s retry=%d want pending/0", after.SendStatus, after.RetryCount)
	}
}

// TestRecordDeadPayloadInvalid：连 recordId 都解析不出来的消息也要留痕，
// 它是队列里唯一一类「没有记录可以承载」的失败。
func TestRecordDeadPayloadInvalid(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	if err := svc.RecordDead(context.Background(), dispatch.DeadMessage{
		Reason: model.DeadReasonPayloadInvalid, Error: "invalid character 'x'", Payload: "not-json",
	}); err != nil {
		t.Fatalf("record dead: %v", err)
	}
	list, err := svc.ListDeadLetters(context.Background(), &sender_v1.ListDeadLettersRequest{
		CurrentPage: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list.Page.Total != 1 || len(list.DeadLetters) != 1 {
		t.Fatalf("total=%d len=%d want 1", list.Page.Total, len(list.DeadLetters))
	}
	got := list.DeadLetters[0]
	if got.RecordId != "" || got.Payload != "not-json" || got.Reason != model.DeadReasonPayloadInvalid {
		t.Fatalf("dead letter=%+v", got)
	}
	// 没有关联记录 → 只能忽略，不能重投。
	gotID, err := strconv.ParseInt(got.Id, 10, 64)
	if err != nil {
		t.Fatalf("dead letter id: %v", err)
	}
	if _, err := svc.RequeueDeadLetter(context.Background(), &common_v1.GetRequest{Id: gotID}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("requeue code=%v want FailedPrecondition", status.Code(err))
	}
	out, err := svc.DiscardDeadLetter(context.Background(), &common_v1.GetRequest{Id: gotID})
	if err != nil {
		t.Fatalf("discard: %v", err)
	}
	if out.Status != model.DeadStatusDiscarded {
		t.Fatalf("status=%s want discarded", out.Status)
	}
}
