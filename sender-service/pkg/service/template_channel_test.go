package service

import (
	"context"
	"strings"
	"testing"

	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"

	"sender-service/pkg/model"
)

// seedChannel 直接落一条渠道，测试只关心绑定与投递分支，不走渠道服务。
func TestCreateTemplateWithChannels(t *testing.T) {
	db := setupMessageTestDB(t)
	for _, c := range []model.MessageChannel{
		{Id: 11, NamespaceId: 1, Code: "feishu", Name: "飞书研发群", Type: model.ChannelTypeFeishu, WebhookUrl: "http://127.0.0.1:1/x", Enabled: true, Version: 1},
		{Id: 12, NamespaceId: 1, Code: "backup", Name: "备用", Type: model.ChannelTypeTest, Enabled: true, Version: 1},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed channel %s: %v", c.Code, err)
		}
	}

	svc := NewTemplateService(db, testApplicationId)
	created, err := svc.CreateTemplate(operatorCtx(1), &sender_v1.CreateTemplateRequest{
		Code: "release", Name: "发布通知", Content: "hi {name}",
		Channels: []string{"feishu", "backup"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(created.Channels) != 2 || created.Channels[0] != "feishu" || created.Channels[1] != "backup" {
		t.Fatalf("created channels = %v, want [feishu backup]", created.Channels)
	}

	// Get 回填顺序
	got, err := svc.GetTemplate(context.Background(), &common_v1.GetRequest{Id: mustParseID(created.Id)})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Join(got.Channels, ",") != "feishu,backup" {
		t.Fatalf("get channels = %v", got.Channels)
	}

	// List 批量回填
	list, err := svc.ListTemplates(context.Background(), &sender_v1.ListTemplatesRequest{CurrentPage: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list.Templates) != 1 || strings.Join(list.Templates[0].Channels, ",") != "feishu,backup" {
		t.Fatalf("list channels = %v", list.Templates)
	}
}

func TestCreateTemplateRejectsUnknownChannel(t *testing.T) {
	db := setupMessageTestDB(t)
	svc := NewTemplateService(db, testApplicationId)
	_, err := svc.CreateTemplate(operatorCtx(1), &sender_v1.CreateTemplateRequest{
		Code: "bad", Name: "n", Content: "c", Channels: []string{"nope"},
	})
	if err == nil || !strings.Contains(err.Error(), "发送渠道不存在") {
		t.Fatalf("err = %v, want 发送渠道不存在", err)
	}
	// 校验失败不能留下半截模板
	var count int64
	if err := db.Model(&model.MessageTemplate{}).Where(model.MessageTemplateColumnCode, "bad").Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("template leaked after failed create: %d", count)
	}
}

func TestUpdateTemplateChannelsOverwriteAndKeep(t *testing.T) {
	db := setupMessageTestDB(t)
	for _, c := range []model.MessageChannel{
		{Id: 21, NamespaceId: 1, Code: "feishu", Name: "飞书", Type: model.ChannelTypeFeishu, Enabled: true, Version: 1},
		{Id: 22, NamespaceId: 1, Code: "backup", Name: "备用", Type: model.ChannelTypeTest, Enabled: true, Version: 1},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed channel: %v", err)
		}
	}
	svc := NewTemplateService(db, testApplicationId)
	created, err := svc.CreateTemplate(operatorCtx(1), &sender_v1.CreateTemplateRequest{
		Code: "t1", Name: "n", Content: "c", Channels: []string{"feishu"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := mustParseID(created.Id)

	// 传 channels = 整体覆盖
	if _, err := svc.UpdateTemplate(operatorCtx(1), &sender_v1.UpdateTemplateRequest{
		Id: id, Channels: []string{"backup", "feishu"}, Version: created.Version,
	}); err != nil {
		t.Fatalf("update with channels: %v", err)
	}
	got, err := svc.GetTemplate(context.Background(), &common_v1.GetRequest{Id: id})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Join(got.Channels, ",") != "backup,feishu" {
		t.Fatalf("after overwrite channels = %v", got.Channels)
	}

	// 不传 channels = 保留原有绑定（老脚本改名称不会把渠道清空）
	if _, err := svc.UpdateTemplate(operatorCtx(1), &sender_v1.UpdateTemplateRequest{
		Id: id, Name: "renamed", Version: got.Version,
	}); err != nil {
		t.Fatalf("update without channels: %v", err)
	}
	after, err := svc.GetTemplate(context.Background(), &common_v1.GetRequest{Id: id})
	if err != nil {
		t.Fatalf("get2: %v", err)
	}
	if after.Name != "renamed" || strings.Join(after.Channels, ",") != "backup,feishu" {
		t.Fatalf("keep binding mismatch: name=%q channels=%v", after.Name, after.Channels)
	}
}

func TestSendMessageUsesTemplateChannels(t *testing.T) {
	db := setupMessageTestDB(t)
	for _, c := range []model.MessageChannel{
		{Id: 31, NamespaceId: 1, Code: "feishu", Name: "飞书", Type: model.ChannelTypeFeishu,
			WebhookUrl: "http://127.0.0.1:1/unreachable", Enabled: true, Version: 1},
		{Id: 32, NamespaceId: 1, Code: "backup", Name: "备用", Type: model.ChannelTypeTest, Enabled: true, Version: 1},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed channel: %v", err)
		}
	}
	tplSvc := NewTemplateService(db, testApplicationId)
	if _, err := tplSvc.CreateTemplate(operatorCtx(1), &sender_v1.CreateTemplateRequest{
		Code: "cd_release_failed", Name: "发布失败", Content: "版本 {version} 失败",
		Channels: []string{"feishu", "backup"},
	}); err != nil {
		t.Fatalf("create template: %v", err)
	}

	msgSvc := NewMessageService(db, testApplicationId)
	// 不指定渠道 → 用模板第一个（飞书），投递不可达但记录落 feishu
	resp, err := msgSvc.SendMessage(operatorCtx(1), &sender_v1.SendMessageRequest{
		Recipient: "研发群", TemplateCode: "cd_release_failed",
		Variables: map[string]string{"version": "v1"},
	})
	if err != nil {
		t.Fatalf("send default channel: %v", err)
	}
	if resp.Channel != "feishu" {
		t.Fatalf("channel = %q, want feishu (template first)", resp.Channel)
	}
	if resp.Content != "版本 v1 失败" {
		t.Fatalf("content = %q", resp.Content)
	}

	// 指定绑定内的渠道 → 正常（test 类型只留痕）
	resp2, err := msgSvc.SendMessage(operatorCtx(1), &sender_v1.SendMessageRequest{
		Recipient: "研发群", TemplateCode: "cd_release_failed", Channel: "backup",
		Variables: map[string]string{"version": "v2"},
	})
	if err != nil {
		t.Fatalf("send bound channel: %v", err)
	}
	if resp2.Channel != "backup" || resp2.SendStatus != model.SendStatusSent {
		t.Fatalf("backup send = channel %q status %q", resp2.Channel, resp2.SendStatus)
	}

	// 指定模板没绑定的渠道 → 拒绝，且不落记录
	if _, err := msgSvc.SendMessage(operatorCtx(1), &sender_v1.SendMessageRequest{
		Recipient: "研发群", TemplateCode: "cd_release_failed", Channel: "email",
		Variables: map[string]string{"version": "v3"},
	}); err == nil || !strings.Contains(err.Error(), "不在模板可用渠道内") {
		t.Fatalf("err = %v, want 不在模板可用渠道内", err)
	}
}
