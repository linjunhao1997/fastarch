package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"

	"sender-service/pkg/model"
)

func TestChannelCRUDAndSecretHidden(t *testing.T) {
	db := setupMessageTestDB(t)
	chSvc := NewChannelService(db, testApplicationId)
	ctx := operatorCtx(7)

	created, err := chSvc.CreateChannel(ctx, &sender_v1.CreateChannelRequest{
		Code: "feishu", Name: "飞书研发群", Type: "webhook",
		WebhookUrl: "https://open.feishu.cn/open-apis/bot/v2/hook/x",
		Secret:     "s3cret", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if !created.SecretConfigured {
		t.Fatal("secret_configured 应为 true")
	}
	if created.Type != model.ChannelTypeWebhook {
		t.Fatalf("type = %q", created.Type)
	}
	// 重复 code 拒绝
	if _, err := chSvc.CreateChannel(ctx, &sender_v1.CreateChannelRequest{
		Code: "feishu", Name: "重复", Type: "webhook", WebhookUrl: "https://x",
	}); err == nil {
		t.Fatal("重复 code 应报错")
	}

	list, err := chSvc.ListChannels(ctx, &sender_v1.ListChannelsRequest{CurrentPage: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Channels) != 1 || list.Channels[0].Code != "feishu" {
		t.Fatalf("list = %+v", list.Channels)
	}

	// 更新：secret 留空保持原密钥，名称与启用状态生效
	if _, err := chSvc.UpdateChannel(ctx, &sender_v1.UpdateChannelRequest{
		Id: mustParseID(created.Id), Name: "飞书测试群", Enabled: false, Version: created.Version,
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	var stored model.MessageChannel
	if err := db.Where(model.MessageChannelColumnCode, "feishu").First(&stored).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if stored.Secret != "s3cret" {
		t.Fatalf("secret 被清空了：%q", stored.Secret)
	}
	if stored.Enabled || stored.Name != "飞书测试群" {
		t.Fatalf("更新没生效：%+v", stored)
	}

	if _, err := chSvc.DeleteChannel(ctx, &common_v1.GetRequest{Id: stored.Id}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	// 软删除后不在列表里，code 带后缀
	list, _ = chSvc.ListChannels(ctx, &sender_v1.ListChannelsRequest{CurrentPage: 1, PageSize: 10})
	if len(list.Channels) != 0 {
		t.Fatalf("删除后列表应为空：%+v", list.Channels)
	}
}

// 模板 + 变量：{x} 与 {{x}} 都要替换；渠道真实投递后记录是 sent。
func TestSendMessageRendersTemplateAndDelivers(t *testing.T) {
	db := setupMessageTestDB(t)
	tplSvc := NewTemplateService(db, testApplicationId)
	chSvc := NewChannelService(db, testApplicationId)
	msgSvc := NewMessageService(db, testApplicationId)
	ctx := operatorCtx(9)

	var gotText string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Text    string `json:"text"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(body, &payload)
		gotText = payload.Text
		if gotText == "" {
			gotText = payload.Content
		}
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer srv.Close()

	if _, err := tplSvc.CreateTemplate(ctx, &sender_v1.CreateTemplateRequest{
		Code: "cd_release_failed", Name: "发布失败", Content: "流水线 {pipeline} 发布失败，环境 {{env}}",
	}); err != nil {
		t.Fatalf("create template: %v", err)
	}
	if _, err := chSvc.CreateChannel(ctx, &sender_v1.CreateChannelRequest{
		Code: "hook", Name: "本地钩子", Type: "webhook", WebhookUrl: srv.URL, Enabled: true,
	}); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	rec, err := msgSvc.SendMessage(ctx, &sender_v1.SendMessageRequest{
		Recipient: "研发群", TemplateCode: "cd_release_failed", Channel: "hook",
		Variables: map[string]string{"pipeline": "fastarch", "env": "dev"},
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if rec.SendStatus != model.SendStatusSent {
		t.Fatalf("status = %q，fail_reason=%q", rec.SendStatus, rec.FailReason)
	}
	if want := "流水线 fastarch 发布失败，环境 dev"; rec.Content != want {
		t.Fatalf("content = %q, want %q", rec.Content, want)
	}
	if gotText != rec.Content {
		t.Fatalf("渠道收到的文本 = %q，want %q", gotText, rec.Content)
	}
}

func TestSendMessageFailsWhenTemplateVariableMissing(t *testing.T) {
	db := setupMessageTestDB(t)
	tplSvc := NewTemplateService(db, testApplicationId)
	msgSvc := NewMessageService(db, testApplicationId)
	ctx := operatorCtx(10)

	if _, err := tplSvc.CreateTemplate(ctx, &sender_v1.CreateTemplateRequest{
		Code: "greet", Name: "问候", Content: "你好 {name}",
	}); err != nil {
		t.Fatalf("create template: %v", err)
	}
	if _, err := msgSvc.SendMessage(ctx, &sender_v1.SendMessageRequest{
		Recipient: "a", TemplateCode: "greet", Channel: "test",
	}); err == nil {
		t.Fatal("缺变量应报错，而不是发出半截消息")
	}
}

// 渠道拒绝（HTTP 500）时记录置 failed 并写 fail_reason，接口不报错（记录留痕优先）。
func TestSendMessageRecordsFailureReason(t *testing.T) {
	db := setupMessageTestDB(t)
	chSvc := NewChannelService(db, testApplicationId)
	msgSvc := NewMessageService(db, testApplicationId)
	ctx := operatorCtx(11)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := chSvc.CreateChannel(ctx, &sender_v1.CreateChannelRequest{
		Code: "bad", Name: "坏钩子", Type: "webhook", WebhookUrl: srv.URL, Enabled: true,
	}); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	rec, err := msgSvc.SendMessage(ctx, &sender_v1.SendMessageRequest{
		Recipient: "x", Content: "hi", Channel: "bad",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if rec.SendStatus != model.SendStatusFailed || rec.FailReason == "" {
		t.Fatalf("应记录失败：status=%q reason=%q", rec.SendStatus, rec.FailReason)
	}
}

// 渠道不存在时明确报错，不静默按模拟投递。
func TestSendMessageUnknownChannelRejected(t *testing.T) {
	db := setupMessageTestDB(t)
	msgSvc := NewMessageService(db, testApplicationId)
	if _, err := msgSvc.SendMessage(operatorCtx(12), &sender_v1.SendMessageRequest{
		Recipient: "x", Content: "hi", Channel: "nope",
	}); err == nil {
		t.Fatal("未知渠道应报错")
	}
}
