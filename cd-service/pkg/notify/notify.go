// Package notify 是发布结果的外部通知出口。
//
// 两条实现：
//   - Sender：走消息中心（sender-service）的「发送渠道 + 消息模板」，好处是发送记录
//     落在消息中心可查、渠道与模板都能在控制台改；
//   - Feishu：直连飞书群机器人，作为没部署 sender 时的兜底。
//
// 通知失败只记日志，绝不能反过来影响发布结果。
package notify

import "context"

// Message 是一条待发通知：既给「模板渲染」用的结构化变量，也给直连卡片用的文本行。
type Message struct {
	Title     string
	Level     string            // error / warning / success
	Lines     []string          // 直连渠道的正文行
	Template  string            // 模板 code（sender 用），如 cd_release_failed
	Variables map[string]string // 模板变量，缺一个都发不出去
	Recipient string            // 接收对象（群名/账号），仅留痕用
	// DedupeKey 是交给消息中心的幂等键：同一个业务事件重投时不会重复发消息。
	DedupeKey string
}

// Result 是一次通知投递的结果快照，用来落在运行记录上（控制台「通知投递」）。
type Result struct {
	// Status：pending / sent / failed；空表示没发（未配置通知）
	Status   string
	Channel  string
	RecordID int64
	Error    string
	// RetryCount 是消息中心已自动重试的次数（sender 返回时带）。
	RetryCount int
}

// Notifier 是通知出口；实现必须自带超时。
type Notifier interface {
	Notify(ctx context.Context, m Message) (Result, error)
}

// Templates 是两条发布通知使用的模板 code（sender 里由迁移/控制台建好）。
const (
	TemplateFailed    = "cd_release_failed"
	TemplateSucceeded = "cd_release_succeeded"
)
