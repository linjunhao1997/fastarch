package conf

import (
	"fmt"
	"os"
	"strings"

	"github.com/linjunhao1997/contrib/pkg/config"
)

// Config 是 sender-service 的配置结构，通用段复用 contrib/pkg/config。
// Sender 特有段：固定应用 id、IAM 判权地址。
type Config struct {
	App      config.App      `mapstructure:"app"`
	Database config.Database `mapstructure:"database"`
	Redis    config.Redis    `mapstructure:"redis"`
	GRpc     config.GRpc     `mapstructure:"grpc"`
	Http     config.Http     `mapstructure:"http"`
	Sender   Sender          `mapstructure:"sender"`
}

// Sender 宿主配置。
type Sender struct {
	// ApplicationId 是 sender 应用在 IAM 注册表中的固定 id（迁移 000010 为 2）。
	ApplicationId int64 `mapstructure:"application_id"`
	// ApplicationCode / ApplicationName 是 sender 应用的展示标识（与 IAM 种子 000010 一致），
	// 用于消息模板/发送记录响应回填"归属应用"摘要，避免跨服务查询。
	ApplicationCode string `mapstructure:"application_code"`
	ApplicationName string `mapstructure:"application_name"`
	// IamAddr 是 IAM gRPC 地址，供入站判权薄客户端透传 JWT 调 CheckPermission。
	// 统一登录后 sender 不再代登录，无需 IAM 服务账号 AK/SK。
	IamAddr string `mapstructure:"iam_addr"`
	// MQ 是投递队列配置；url 为空表示不启用队列，退回「接口内同步投递」的老路径。
	MQ MQ `mapstructure:"mq"`
}

// MQ 是 RabbitMQ 投递队列配置。
// 队列只负责「什么时候投」，事实状态一律落 t_message_record，broker 挂了也不丢消息。
type MQ struct {
	// URL 形如 amqp://user:pass@host:5672/；为空则关闭队列路径。
	URL string `mapstructure:"url"`
	// Prefix 是队列名前缀，用来让 dev/test 两套栈共用一个 broker 时互不串消息。
	Prefix string `mapstructure:"prefix"`
	// MaxRetry 是自动重试上限，超过后停在 failed，等人工重发。
	MaxRetry int `mapstructure:"max_retry"`
	// Prefetch 是单消费者未确认消息上限，防止一次拉太多把内存撑爆。
	Prefetch int `mapstructure:"prefetch"`
}

// Enabled 表示启用了队列路径。
func (m MQ) Enabled() bool {
	return strings.TrimSpace(m.URL) != ""
}

// ExpandMQURL 展开 sender.mq.url 里的 ${VAR} / $VAR 占位符。
//
// 通用段的 database.dsn 由 contrib 统一展开，mq.url 是 sender 特有的，在这里补一次，
// 这样 broker 口令可以走 Secret 注入而不必写进仓库。变量缺失直接报错——否则会拼出
// amqp://fastarch:@host 这种半截地址，启动后只得到含糊的认证失败。
func (c *Config) ExpandMQURL() error {
	if !strings.Contains(c.Sender.MQ.URL, "$") {
		return nil
	}
	var missing []string
	expanded := os.Expand(c.Sender.MQ.URL, func(key string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		missing = append(missing, key)
		return ""
	})
	if len(missing) > 0 {
		return fmt.Errorf("sender.mq.url 缺少环境变量：%s", strings.Join(missing, "、"))
	}
	c.Sender.MQ.URL = expanded
	return nil
}
