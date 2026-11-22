package release

import (
	"errors"
	"testing"
	"time"

	"cd-service/pkg/model"
)

func TestPipelineByCode(t *testing.T) {
	m, _, _ := setup(t)
	p, err := m.PipelineByCode("demo-web")
	if err != nil {
		t.Fatalf("PipelineByCode: %v", err)
	}
	if p.Code != "demo-web" || p.Name != "Demo" {
		t.Fatalf("pipeline = %+v", p)
	}
	if _, err := m.PipelineByCode("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing pipeline should return ErrNotFound, got %v", err)
	}
}

func TestWebhookEvents(t *testing.T) {
	m, _, db := setup(t)
	if err := db.AutoMigrate(&model.WebhookEvent{}); err != nil {
		t.Fatalf("migrate webhook event: %v", err)
	}
	base := time.Now()
	for i, status := range []string{"accepted", "ignored", "conflict"} {
		ev := &model.WebhookEvent{
			PipelineID: 1, Provider: "github", Event: "push",
			Repo: "linjunhao1997/fastarch", Branch: "main", Version: "sha-abcdef1",
			Status: status, Message: status, PayloadHash: "hash", CreateTime: base.Add(time.Duration(i) * time.Second),
		}
		if err := m.RecordWebhookEvent(ev); err != nil {
			t.Fatalf("RecordWebhookEvent: %v", err)
		}
	}
	events, err := m.WebhookEvents(2)
	if err != nil {
		t.Fatalf("WebhookEvents: %v", err)
	}
	if len(events) != 2 || events[0].Status != "conflict" || events[1].Status != "ignored" {
		t.Fatalf("events = %+v", events)
	}
	var count int64
	db.Model(&model.WebhookEvent{}).Count(&count)
	if count != 3 {
		t.Fatalf("count = %d", count)
	}
}
