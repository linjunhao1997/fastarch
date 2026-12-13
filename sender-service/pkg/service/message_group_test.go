package service

import (
	"testing"

	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
)

// TestListMessagesGroupsByMessageKey：同一业务幂等键广播到两个渠道 → 列表只返回一组，
// 组内两个渠道状态都能看到（一次发送不该显示成两行）。
func TestListMessagesGroupsByMessageKey(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	svc.UseQueue(&fakeQueue{})
	seedTemplate(t, svc, "tpl-group", "发布失败：{version}", "hook-a", "hook-b")
	seedChannel(t, svc, "hook-a", "http://127.0.0.1:1/a")
	seedChannel(t, svc, "hook-b", "http://127.0.0.1:1/b")

	if _, err := svc.SendMessage(operatorCtx(7), &sender_v1.SendMessageRequest{
		Recipient: "ops", TemplateCode: "tpl-group",
		Variables: map[string]string{"version": "1.0.0"}, DedupeKey: "cd-run-9",
	}); err != nil {
		t.Fatalf("send: %v", err)
	}

	res, err := svc.ListMessages(operatorCtx(7), &sender_v1.ListMessagesRequest{CurrentPage: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Records) != 1 {
		t.Fatalf("groups=%d want 1", len(res.Records))
	}
	if got := len(res.Records[0].ChannelResults); got != 2 {
		t.Fatalf("channel results=%d want 2", got)
	}
	if res.Page.Total != 1 {
		t.Fatalf("total=%d want 1（分页单位是消息组）", res.Page.Total)
	}

	// 渠道过滤命中组内任一渠道时返回整组，方便顺着失败渠道定位同一条消息。
	filtered, err := svc.ListMessages(operatorCtx(7), &sender_v1.ListMessagesRequest{
		CurrentPage: 1, PageSize: 10, Channel: "hook-b",
	})
	if err != nil {
		t.Fatalf("list by channel: %v", err)
	}
	if len(filtered.Records) != 1 || len(filtered.Records[0].ChannelResults) != 2 {
		t.Fatalf("channel filter: groups=%d results=%d", len(filtered.Records), len(filtered.Records[0].ChannelResults))
	}
}

// TestListMessagesKeepsManualSendsSeparate：没有 dedupe_key 的手工发送各自成组，不能被并成一行。
func TestListMessagesKeepsManualSendsSeparate(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewMessageService(db, testApplicationId)
	svc.UseQueue(&fakeQueue{})
	seedChannel(t, svc, "hook-a", "http://127.0.0.1:1/a")

	for i := 0; i < 2; i++ {
		if _, err := svc.SendMessage(operatorCtx(7), &sender_v1.SendMessageRequest{
			Recipient: "ops", Content: "manual ping", Channel: "hook-a",
		}); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}

	res, err := svc.ListMessages(operatorCtx(7), &sender_v1.ListMessagesRequest{CurrentPage: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(res.Records) != 2 {
		t.Fatalf("groups=%d want 2（手工发送不聚合成一条）", len(res.Records))
	}
	for _, record := range res.Records {
		if len(record.ChannelResults) != 1 {
			t.Fatalf("channel results=%d want 1", len(record.ChannelResults))
		}
	}
}
