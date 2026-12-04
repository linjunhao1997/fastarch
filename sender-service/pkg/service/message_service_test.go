package service

import (
	"context"
	"errors"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/linjunhao1997/contrib/pkg/authz"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"github.com/spf13/cast"
	"gorm.io/gorm"

	"sender-service/pkg/model"
)

const testApplicationId int64 = 2

func setupMessageTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := model.AutoMigrateModels(db); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// operatorCtx 注入审计身份（authz 身份仅审计用；判权由拦截器保证，测试直接注入）。
func operatorCtx(accountId int64) context.Context {
	return authz.WithAccountId(context.Background(), accountId)
}

func TestSendMessageCreatesSentRecord(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	resp, err := svc.SendMessage(operatorCtx(42), &sender_v1.SendMessageRequest{
		Recipient:    "user@example.com",
		TemplateCode: "welcome",
		Content:      "hello",
		Channel:      "email",
	})
	if err != nil {
		t.Fatalf("send message: %v", err)
	}
	if resp.SendStatus != model.SendStatusSent {
		t.Fatalf("send_status = %q, want %q", resp.SendStatus, model.SendStatusSent)
	}
	if resp.CreatedBy != "42" || resp.UpdatedBy != "42" {
		t.Fatalf("audit fields = (%q,%q), want 42/42", resp.CreatedBy, resp.UpdatedBy)
	}

	var got model.MessageRecord
	if err := db.First(&got, "id = ?", mustParseID(resp.Id)).Error; err != nil {
		t.Fatalf("query record: %v", err)
	}
	if got.SendStatus != model.SendStatusSent {
		t.Fatalf("persisted send_status = %q, want sent", got.SendStatus)
	}
	if got.ApplicationId != testApplicationId {
		t.Fatalf("application_id = %d, want %d (system marker)", got.ApplicationId, testApplicationId)
	}
	if got.NamespaceId != 1 {
		t.Fatalf("namespace_id = %d, want 1 (default namespace)", got.NamespaceId)
	}
	if got.Recipient != "user@example.com" || got.Channel != "email" {
		t.Fatalf("record fields mismatch: recipient=%q channel=%q", got.Recipient, got.Channel)
	}
}

func TestGetMessageScopedToNamespaceAndNotDeleted(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	ctxOwn := authz.WithDataNamespaceId(operatorCtx(7), 901)
	resp, err := svc.SendMessage(ctxOwn, &sender_v1.SendMessageRequest{Recipient: "a", Content: "c"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	id := mustParseID(resp.Id)

	// 同数据命名空间能取到
	if _, err := svc.GetMessage(ctxOwn, &common_v1.GetRequest{Id: id}); err != nil {
		t.Fatalf("get own record: %v", err)
	}
	// 跨数据命名空间查询按不存在处理
	ctxOther := authz.WithDataNamespaceId(context.Background(), 902)
	if _, err := svc.GetMessage(ctxOther, &common_v1.GetRequest{Id: id}); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("cross-namespace get err = %v, want ErrMessageNotFound", err)
	}

	// 软删除后查询按不存在处理
	if _, err := svc.DeleteMessage(ctxOwn, &common_v1.GetRequest{Id: id}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.GetMessage(ctxOwn, &common_v1.GetRequest{Id: id}); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("get deleted err = %v, want ErrMessageNotFound", err)
	}
}

func TestDeleteMessageSoftDeletesWithAudit(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	resp, err := svc.SendMessage(operatorCtx(9), &sender_v1.SendMessageRequest{Recipient: "b", Content: "c"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	id := mustParseID(resp.Id)
	if _, err := svc.DeleteMessage(operatorCtx(9), &common_v1.GetRequest{Id: id}); err != nil {
		t.Fatalf("delete: %v", err)
	}

	var got model.MessageRecord
	// Unscoped 不可用（未启用 gorm.DeletedAt），直接按 id 查行
	if err := db.Where("id = ?", id).First(&got).Error; err != nil {
		t.Fatalf("query raw row: %v", err)
	}
	if !got.IsDeleted {
		t.Fatal("is_deleted not set")
	}
	if got.UpdatedBy != "9" {
		t.Fatalf("updated_by = %q, want 9", got.UpdatedBy)
	}
}

func TestListMessagesFiltersByNamespaceAndStatus(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	for i := 0; i < 3; i++ {
		if _, err := svc.SendMessage(operatorCtx(1), &sender_v1.SendMessageRequest{
			Recipient: "list@example.com", Content: "c", Channel: "email",
		}); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	// 插入一条跨数据命名空间记录（application_id 是同一宿主系统标记）
	cross := model.MessageRecord{Id: 123456, ApplicationId: testApplicationId, NamespaceId: 999, Recipient: "x", SendStatus: model.SendStatusSent, Version: 1}
	if err := db.Create(&cross).Error; err != nil {
		t.Fatalf("seed cross-namespace: %v", err)
	}

	resp, err := svc.ListMessages(context.Background(), &sender_v1.ListMessagesRequest{
		CurrentPage: 1, PageSize: 10, SendStatus: model.SendStatusSent,
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if resp.Page.Total != 3 {
		t.Fatalf("total = %d, want 3 (cross-namespace excluded)", resp.Page.Total)
	}
	if len(resp.Records) != 3 {
		t.Fatalf("records = %d, want 3", len(resp.Records))
	}
	// 跨命名空间列表只看得到属于自己的记录
	other, err := svc.ListMessages(authz.WithDataNamespaceId(context.Background(), 999), &sender_v1.ListMessagesRequest{
		CurrentPage: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("list other namespace: %v", err)
	}
	if other.Page.Total != 1 || len(other.Records) != 1 || other.Records[0].Id != "123456" {
		t.Fatalf("other namespace list = %+v, want only cross record", other)
	}
}

func mustParseID(s string) int64 {
	return cast.ToInt64(s)
}

// TestDynamicDataNamespaceOwnership 数据归属由 IAM 校验后的 dataNamespaceId 决定（ADR-0010），
// 未注入时回落默认命名空间 1；不同命名空间的记录互相隔离。dataAppId 只用于功能入口展示摘要。
func TestDynamicDataNamespaceOwnership(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)

	// 上下文注入 dataNamespaceId=901（订单）与 dataAppId=901/appCode=order（仅展示）。
	ctxOrder := authz.WithDataNamespaceId(
		authz.WithDataAppId(authz.WithDataAppCode(operatorCtx(42), "order"), 901), 901)
	orderResp, err := svc.SendMessage(ctxOrder, &sender_v1.SendMessageRequest{Recipient: "a", Content: "c"})
	if err != nil {
		t.Fatalf("send under order: %v", err)
	}
	if orderResp.Application == nil || orderResp.Application.Code != "order" || orderResp.Application.Id != "901" {
		t.Fatalf("order summary = %+v, want code=order id=901", orderResp.Application)
	}
	var row model.MessageRecord
	if err := db.Where(model.MessageRecordColumnId, cast.ToInt64(orderResp.Id)).First(&row).Error; err != nil {
		t.Fatalf("load row: %v", err)
	}
	if row.NamespaceId != 901 {
		t.Fatalf("stored namespace_id = %d, want 901", row.NamespaceId)
	}
	if row.ApplicationId != testApplicationId {
		t.Fatalf("stored application_id = %d, want %d (system marker)", row.ApplicationId, testApplicationId)
	}

	// 回落：不带 dataNamespaceId 用默认命名空间 1。
	fallback, err := svc.SendMessage(operatorCtx(42), &sender_v1.SendMessageRequest{Recipient: "b", Content: "c"})
	if err != nil {
		t.Fatalf("send fallback: %v", err)
	}
	var fallbackRow model.MessageRecord
	if err := db.Where(model.MessageRecordColumnId, cast.ToInt64(fallback.Id)).First(&fallbackRow).Error; err != nil {
		t.Fatalf("load fallback row: %v", err)
	}
	if fallbackRow.NamespaceId != 1 {
		t.Fatalf("fallback namespace_id = %d, want 1", fallbackRow.NamespaceId)
	}

	// 隔离：订单上下文列表只看到 901 的记录，看不到默认命名空间的。
	list, err := svc.ListMessages(ctxOrder, &sender_v1.ListMessagesRequest{CurrentPage: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list order: %v", err)
	}
	if len(list.Records) != 1 || list.Records[0].Id != orderResp.Id {
		t.Fatalf("order list size = %d, want 1 (only 901 record)", len(list.Records))
	}
}
