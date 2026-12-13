package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	sender_v1 "github.com/linjunhao1997/idl/pb/sender"

	"sender-service/pkg/dispatch"
)

// AlertConfig 是投递异常巡检的运行参数（由 server 从 sender.alert 配置段注入）。
// 这里不定默认值，normalized 里兜底，避免配置漏写导致「静默不告警」。
type AlertConfig struct {
	Enabled             bool
	Channel             string
	Recipient           string
	Interval            time.Duration
	Cooldown            time.Duration
	QueueDepthThreshold int64
	PendingTimeout      time.Duration
}

func (c AlertConfig) normalized() AlertConfig {
	if c.Interval <= 0 {
		c.Interval = time.Minute
	}
	if c.Cooldown <= 0 {
		c.Cooldown = 10 * time.Minute
	}
	if c.QueueDepthThreshold <= 0 {
		c.QueueDepthThreshold = 50
	}
	if c.PendingTimeout <= 0 {
		c.PendingTimeout = 5 * time.Minute
	}
	if strings.TrimSpace(c.Channel) == "" {
		c.Channel = "feishu"
	}
	return c
}

// WatchDelivery 起一个巡检循环：每个周期采集一次快照，命中异常就发一条告警。
// 告警走消息中心自己的渠道（同一条投递链路），所以它同时也在验证链路本身。
func (s *MessageService) WatchDelivery(ctx context.Context, cfg AlertConfig) {
	cfg = cfg.normalized()
	if !cfg.Enabled {
		slog.Info("sender delivery alert watch disabled")
		return
	}
	slog.Info("sender delivery alert watch started",
		"interval", cfg.Interval, "cooldown", cfg.Cooldown,
		"channel", cfg.Channel, "recipient", cfg.Recipient,
		"queue_depth_threshold", cfg.QueueDepthThreshold, "pending_timeout", cfg.PendingTimeout)
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.checkDeliveryAlerts(ctx, cfg, now)
		}
	}
}

// checkDeliveryAlerts 是单轮巡检：只做判断与触发，阈值全部来自配置。
func (s *MessageService) checkDeliveryAlerts(ctx context.Context, cfg AlertConfig, now time.Time) {
	health := s.DeliveryHealthOf(ctx)

	if !health.QueueAvailable && health.QueueError != "" {
		s.raiseDeliveryAlert(ctx, cfg, now, "queue_unavailable",
			fmt.Sprintf("投递队列不可观测：%s。消息可能停在队列里，请检查 RabbitMQ 与 sender 连接。", health.QueueError))
	}

	if name, depth, ok := mainQueueStat(health.Queues); ok && depth > cfg.QueueDepthThreshold {
		s.raiseDeliveryAlert(ctx, cfg, now, "queue_backlog",
			fmt.Sprintf("主队列 %s 积压 %d 条（阈值 %d），消费者 %d 个。投递可能变慢或已停止消费。",
				name, depth, cfg.QueueDepthThreshold, consumersOf(health.Queues, name)))
	}

	if health.DeadNew > 0 {
		s.raiseDeliveryAlert(ctx, cfg, now, "dead_letter",
			fmt.Sprintf("新增 %d 条投递异常待处理，请到「消息中心 → 投递异常」查看并重投或忽略。", health.DeadNew))
	}

	if health.OldestPendingSeconds > int64(cfg.PendingTimeout/time.Second) {
		s.raiseDeliveryAlert(ctx, cfg, now, "pending_timeout",
			fmt.Sprintf("有记录滞留超过 %s（最老一条已等待 %ds，待发送 %d、重试中 %d），请检查渠道与 worker。",
				cfg.PendingTimeout, health.OldestPendingSeconds, health.Pending, health.Retrying))
	}
}

// raiseDeliveryAlert 发一条告警：
// 去重键 = alert:<kind>:<时间桶>，同一时间桶内重复巡检只落一条记录，进程重启也不会补发。
// 告警发送失败只记日志——不能因为告警发不出去而拖垮巡检本身。
func (s *MessageService) raiseDeliveryAlert(ctx context.Context, cfg AlertConfig, now time.Time, kind, detail string) {
	bucket := now.Unix() / int64(cfg.Cooldown/time.Second)
	key := fmt.Sprintf("%s%s:%d", alertDedupePrefix, kind, bucket)
	content := fmt.Sprintf("【投递告警】%s\n时间：%s\n详情：%s", alertTitle(kind), now.Format("2006-01-02 15:04:05"), detail)

	// 不带 template_code：告警正文就是最终内容，少一层模板依赖（模板被删也不至于告警哑掉）。
	_, err := s.SendMessage(ctx, &sender_v1.SendMessageRequest{
		Recipient: cfg.Recipient,
		Content:   content,
		Channel:   cfg.Channel,
		DedupeKey: key,
	})
	if err != nil {
		slog.Warn("sender delivery alert send failed", "kind", kind, "channel", cfg.Channel, "error", err)
		return
	}
	slog.Info("sender delivery alert sent", "kind", kind, "channel", cfg.Channel, "recipient", cfg.Recipient)
}

func alertTitle(kind string) string {
	switch kind {
	case "queue_unavailable":
		return "队列不可用"
	case "queue_backlog":
		return "队列积压"
	case "dead_letter":
		return "投递异常新增"
	case "pending_timeout":
		return "发送滞留"
	default:
		return kind
	}
}

// mainQueueStat 从队列快照里找出主队列（名以 sender.dispatch 结尾）。
func mainQueueStat(queues []dispatch.QueueStat) (string, int64, bool) {
	for _, q := range queues {
		if strings.HasSuffix(q.Name, "sender.dispatch") {
			return q.Name, int64(q.Messages), true
		}
	}
	return "", 0, false
}

func consumersOf(queues []dispatch.QueueStat, name string) int64 {
	for _, q := range queues {
		if q.Name == name {
			return int64(q.Consumers)
		}
	}
	return 0
}
