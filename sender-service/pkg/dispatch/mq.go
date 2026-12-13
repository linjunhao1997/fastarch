// Package dispatch 把「发消息」从接口线程里挪到 RabbitMQ 后面：
// 接口只落库 + 投递一条触发消息，后台 worker 真正投递，失败按延迟队列分级重试。
//
// 设计取舍：
//   - 队列只做触发与调度，消息状态始终以 t_message_record 为准，
//     broker 清空或重启也能靠补偿扫描把 pending/retrying 重新排回队列；
//   - 分级延迟重试用「TTL 队列 + 死信回主队列」实现，不装插件，镜像保持官方原样；
//   - 幂等靠记录上的 dedupe_key 唯一键，worker 重复消费也只发一次。
package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// retryDelays 是自动重试的退避梯度，长度即「最多自动重试几次」的默认上限。
// 10s 覆盖网络抖动，1m/5m 覆盖对端恢复，30m 是「等人工发现」的最后一次。
var retryDelays = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute}

// Config 是队列客户端配置。
type Config struct {
	URL      string
	Prefix   string
	MaxRetry int
	Prefetch int
}

// Handler 是 worker 需要业务方提供的两个能力：
// Deliver 真正投递一条记录并返回下一次重试层级（-1 表示到此为止），
// DueRecordIDs 返回「该投但没在队列里」的记录（补偿扫描用）。
type Handler interface {
	Deliver(ctx context.Context, recordID int64) (nextTier int, err error)
	DueRecordIDs(ctx context.Context, limit int) ([]int64, error)
}

// DeadMessage 是一条「投递层放弃」的消息：连 recordID 都取不出来，
// 或者业务方明确不再重试，只有业务侧留痕才不会凭空消失。
type DeadMessage struct {
	RecordID int64
	Reason   string
	Error    string
	Payload  string
}

// DeadRecorder 是可选能力，不塞进 Handler 是为了不让已有实现被迫改造。
type DeadRecorder interface {
	RecordDead(ctx context.Context, m DeadMessage) error
}

// recordDead 尽力留痕：留痕本身失败只记日志，不能让毒消息堵住队列。
func recordDead(ctx context.Context, h Handler, m DeadMessage) {
	r, ok := h.(DeadRecorder)
	if !ok {
		slog.Warn("sender worker has no dead letter recorder", "reason", m.Reason)
		return
	}
	if err := r.RecordDead(ctx, m); err != nil {
		slog.Error("sender worker record dead letter failed", "reason", m.Reason, "error", err)
	}
}

// Client 持有连接与队列拓扑；publish 用 confirm 模式，确保 broker 真的收下了。
type Client struct {
	cfg Config

	mu   sync.Mutex
	conn *amqp.Connection
	pub  *amqp.Channel
}

// payload 是队列消息体：只带记录 id，其余信息一律回库读，避免消息体和库表不一致。
type payload struct {
	RecordID int64 `json:"recordId"`
}

// New 建立连接并声明拓扑；连不上直接报错（配置显式启用队列时，静默降级比失败更危险）。
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.Prefix) == "" {
		cfg.Prefix = "fastarch"
	}
	if cfg.Prefetch <= 0 {
		cfg.Prefetch = 10
	}
	if cfg.MaxRetry <= 0 || cfg.MaxRetry > len(retryDelays) {
		cfg.MaxRetry = len(retryDelays)
	}
	c := &Client{cfg: cfg}
	if err := c.connect(); err != nil {
		return nil, err
	}
	return c, nil
}

// MaxRetry 返回生效的自动重试上限。
func (c *Client) MaxRetry() int { return c.cfg.MaxRetry }

// Close 关闭连接（publish channel 随连接一起关）。
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pub != nil {
		_ = c.pub.Close()
		c.pub = nil
	}
	if c.conn != nil {
		err := c.conn.Close()
		c.conn = nil
		return err
	}
	return nil
}

func (c *Client) name(short string) string { return c.cfg.Prefix + "." + short }

func (c *Client) mainQueue() string { return c.name("sender.dispatch") }

func (c *Client) retryQueue(tier int) string { return c.name(fmt.Sprintf("sender.retry.%d", tier)) }

// connect 建连、开 confirm channel、声明全部队列。
// 延迟队列用 x-message-ttl + 死信回主队列：消息在队列里躺够时间就被重新投递。
func (c *Client) connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	conn, err := amqp.Dial(c.cfg.URL)
	if err != nil {
		return fmt.Errorf("连接 RabbitMQ 失败：%w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("打开 channel 失败：%w", err)
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return fmt.Errorf("开启 publisher confirm 失败：%w", err)
	}
	if err := declareTopology(ch, c.mainQueue(), c.retryQueue, c.deadQueue(), c.cfg.MaxRetry); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return err
	}
	c.conn, c.pub = conn, ch
	return nil
}

func (c *Client) deadQueue() string { return c.name("sender.dead") }

// declareTopology 声明主队列、分级延迟队列与死信队列。
func declareTopology(ch *amqp.Channel, mainQ string, retryQ func(int) string, deadQ string, maxRetry int) error {
	if _, err := ch.QueueDeclare(mainQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("声明主队列失败：%w", err)
	}
	if _, err := ch.QueueDeclare(deadQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("声明死信队列失败：%w", err)
	}
	for tier := 0; tier < maxRetry; tier++ {
		args := amqp.Table{
			"x-message-ttl":             int32(retryDelays[tier] / time.Millisecond),
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": mainQ,
		}
		if _, err := ch.QueueDeclare(retryQ(tier), true, false, false, false, args); err != nil {
			return fmt.Errorf("声明延迟队列 tier=%d 失败：%w", tier, err)
		}
	}
	return nil
}

// ensure 在连接或 channel 已关闭时重连，供每次 publish 前调用。
func (c *Client) ensure() error {
	c.mu.Lock()
	alive := c.conn != nil && !c.conn.IsClosed() && c.pub != nil && !c.pub.IsClosed()
	c.mu.Unlock()
	if alive {
		return nil
	}
	return c.connect()
}

// Publish 投递一条「现在就发」的触发消息。
func (c *Client) Publish(ctx context.Context, recordID int64) error {
	return c.publishTo(ctx, c.mainQueue(), recordID)
}

// PublishRetry 投递到第 tier 个延迟队列，消息过期后由死信交换机送回主队列。
func (c *Client) PublishRetry(ctx context.Context, recordID int64, tier int) error {
	if tier < 0 || tier >= c.cfg.MaxRetry {
		return fmt.Errorf("重试层级越界：%d", tier)
	}
	return c.publishTo(ctx, c.retryQueue(tier), recordID)
}

func (c *Client) publishTo(ctx context.Context, queue string, recordID int64) error {
	body, err := json.Marshal(payload{RecordID: recordID})
	if err != nil {
		return fmt.Errorf("构造队列消息失败：%w", err)
	}
	if err := c.ensure(); err != nil {
		return err
	}
	c.mu.Lock()
	ch := c.pub
	dc, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", queue, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    fmt.Sprintf("%d", recordID),
		Timestamp:    time.Now(),
		Body:         body,
	})
	c.mu.Unlock()
	if err != nil {
		return fmt.Errorf("投递队列失败：%w", err)
	}
	ok, err := dc.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("等待 broker 确认失败：%w", err)
	}
	if !ok {
		return fmt.Errorf("broker 未确认（nack）")
	}
	return nil
}

// QueueStat 是队列的运行时快照。
// 用 passive declare（QueueInspect）从 broker 读，不消费消息，也不需要 management 插件；
// unacked 拿不到（prefetch 很小，未确认量本身有界），看板只展示「堆积 + 消费者」两个信号。
type QueueStat struct {
	Name      string `json:"name"`
	Messages  int    `json:"messages"`
	Consumers int    `json:"consumers"`
}

// QueueNames 返回本前缀下的全部队列：主队列、各级延迟重试队列、死信队列。
// 顺序固定，看板按这个顺序展示，同一前缀的 dev/test 两套栈互不干扰。
func (c *Client) QueueNames() []string {
	names := make([]string, 0, c.cfg.MaxRetry+2)
	names = append(names, c.mainQueue())
	for tier := 0; tier < c.cfg.MaxRetry; tier++ {
		names = append(names, c.retryQueue(tier))
	}
	return append(names, c.deadQueue())
}

// Inspect 读取全部队列的深度与消费者数。
// 连接断开时先重连；任一队列查询失败整体返回错误，让上层把「不可观测」也当成异常暴露出来。
func (c *Client) Inspect() ([]QueueStat, error) {
	if err := c.ensure(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pub == nil || c.pub.IsClosed() {
		return nil, fmt.Errorf("投递连接不可用")
	}
	names := c.QueueNames()
	stats := make([]QueueStat, 0, len(names))
	for _, name := range names {
		q, err := c.pub.QueueInspect(name)
		if err != nil {
			return nil, fmt.Errorf("查询队列 %s 失败：%w", name, err)
		}
		stats = append(stats, QueueStat{Name: name, Messages: q.Messages, Consumers: q.Consumers})
	}
	return stats, nil
}

// Consumer 是独立的一条消费连接：消费端断线重连不影响 publish 侧。
type Consumer struct {
	client *Client
	tag    string
}

// NewConsumer 构造消费者（tag 用于在管理台区分实例）。
func NewConsumer(c *Client, tag string) *Consumer {
	if strings.TrimSpace(tag) == "" {
		tag = "sender-worker"
	}
	return &Consumer{client: c, tag: tag}
}

// Run 阻塞消费主队列，直到 ctx 取消；连接断开会自动重连。
func (cs *Consumer) Run(ctx context.Context, h Handler) error {
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		if err := cs.consumeOnce(ctx, h); err != nil && ctx.Err() == nil {
			slog.Warn("sender worker consume interrupted", "error", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(3 * time.Second):
			}
		}
	}
}

func (cs *Consumer) consumeOnce(ctx context.Context, h Handler) error {
	conn, err := amqp.Dial(cs.client.cfg.URL)
	if err != nil {
		return fmt.Errorf("消费端连接失败：%w", err)
	}
	defer func() { _ = conn.Close() }()
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("消费端打开 channel 失败：%w", err)
	}
	defer func() { _ = ch.Close() }()
	if err := ch.Qos(cs.client.cfg.Prefetch, 0, false); err != nil {
		return fmt.Errorf("设置 prefetch 失败：%w", err)
	}
	deliveries, err := ch.Consume(cs.client.mainQueue(), cs.tag, false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("订阅主队列失败：%w", err)
	}
	slog.Info("sender worker consuming", "queue", cs.client.mainQueue())
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("投递通道已关闭")
			}
			cs.handleOne(ctx, h, d)
		}
	}
}

// handleOne 处理单条消息：投递成功或已到终态才 ack；
// 需要重试时把记录排进延迟队列再 ack，避免同一条消息在队列里反复重投。
func (cs *Consumer) handleOne(ctx context.Context, h Handler, d amqp.Delivery) {
	var p payload
	if err := json.Unmarshal(d.Body, &p); err != nil {
		// 消息体都不是约定格式：这条消息永远不会成功，ack 掉之前先留痕，
		// 否则控制台上什么都看不到（这正是「死信可见」要补的洞）。
		slog.Warn("sender worker bad payload", "error", err)
		recordDead(ctx, h, DeadMessage{
			Reason:  "payload_invalid",
			Error:   err.Error(),
			Payload: clipPayload(d.Body),
		})
		_ = d.Ack(false)
		return
	}
	tier, derr := safeDeliver(ctx, h, p.RecordID)
	if derr != nil {
		slog.Warn("sender worker deliver failed", "record_id", p.RecordID, "error", derr)
	}
	if tier >= 0 {
		// 排进延迟队列失败时不 ack：让 broker 重投，比丢消息安全。
		if err := cs.client.PublishRetry(ctx, p.RecordID, tier); err != nil {
			slog.Warn("sender worker schedule retry failed", "record_id", p.RecordID, "tier", tier, "error", err)
			_ = d.Nack(false, true)
			return
		}
	}
	_ = d.Ack(false)
}

// safeDeliver 挡住业务 panic：单条消息出问题不能把整个 worker 打死。
func safeDeliver(ctx context.Context, h Handler, recordID int64) (tier int, err error) {
	defer func() {
		if r := recover(); r != nil {
			tier, err = -1, fmt.Errorf("投递处理异常：%v", r)
		}
	}()
	return h.Deliver(ctx, recordID)
}

// SweepLoop 周期性把「该发但没在队列里」的记录重新排回主队列：
// publish 时 broker 不可用、或进程重启丢掉在途消息，都靠它兜底。
func (cs *Consumer) SweepLoop(ctx context.Context, h Handler, every time.Duration) {
	if every <= 0 {
		every = time.Minute
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ids, err := h.DueRecordIDs(ctx, 100)
			if err != nil {
				slog.Warn("sender sweep query failed", "error", err)
				continue
			}
			for _, id := range ids {
				if err := cs.client.Publish(ctx, id); err != nil {
					slog.Warn("sender sweep republish failed", "record_id", id, "error", err)
					break
				}
			}
			if len(ids) > 0 {
				slog.Info("sender sweep republished", "count", len(ids))
			}
		}
	}
}

// DelayOf 返回第 tier 级重试的延迟，供状态提示使用。
func DelayOf(tier int) time.Duration {
	if tier < 0 || tier >= len(retryDelays) {
		return 0
	}
	return retryDelays[tier]
}

// Tiers 返回退避梯度长度。
func Tiers() int { return len(retryDelays) }

// clipPayload 截断原始消息体：留证据用，别让一条脏消息把表撑爆。
func clipPayload(b []byte) string {
	const max = 2000
	if len(b) <= max {
		return string(b)
	}
	return string(b[:max]) + "…(truncated)"
}
