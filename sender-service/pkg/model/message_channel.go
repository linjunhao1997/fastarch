package model

import "time"

// MessageChannel 发送渠道（t_message_channel）：一条可投递的出口配置。
// code 在命名空间内唯一，发送记录的 channel 字段存的就是这里的 code。
// 删除策略：业务型（软删除 + 审计字段 + code 加删除时间戳后缀规避唯一键冲突）。
type MessageChannel struct {
	Id            int64     `gorm:"column:id;primaryKey"`
	ApplicationId int64     `gorm:"column:application_id"`
	NamespaceId   int64     `gorm:"column:namespace_id"`
	Code          string    `gorm:"column:code;size:64"`
	Name          string    `gorm:"column:name;size:64"`
	Type          string    `gorm:"column:type;size:32"`
	WebhookUrl    string    `gorm:"column:webhook_url;size:512"`
	Secret        string    `gorm:"column:secret;size:255"`
	Enabled       bool      `gorm:"column:enabled;default:true"`
	Remark        string    `gorm:"column:remark;size:255"`
	Version       int64     `gorm:"column:version"`
	IsDeleted     bool      `gorm:"column:is_deleted;default:false"`
	CreatedBy     string    `gorm:"column:created_by;size:64"`
	UpdatedBy     string    `gorm:"column:updated_by;size:64"`
	CreateTime    time.Time `gorm:"column:create_time"`
	UpdateTime    time.Time `gorm:"column:update_time"`
}

func (m *MessageChannel) TableName() string {
	return "t_message_channel"
}

// MessageChannelFields 是显式查询列清单（禁止 SELECT *）。
var MessageChannelFields = []string{
	MessageChannelColumnId, MessageChannelColumnApplicationId, MessageChannelColumnNamespaceId,
	MessageChannelColumnCode, MessageChannelColumnName, MessageChannelColumnType,
	MessageChannelColumnWebhookUrl, MessageChannelColumnSecret,
	MessageChannelColumnEnabled, MessageChannelColumnRemark,
	MessageChannelColumnVersion, MessageChannelColumnIsDeleted,
	MessageChannelColumnCreatedBy, MessageChannelColumnUpdatedBy,
	MessageChannelColumnCreateTime, MessageChannelColumnUpdateTime,
}

// 渠道类型取值（字典 channel_type 的代码值）。
const (
	ChannelTypeWebhook = "webhook"
	ChannelTypeEmail   = "email"
	ChannelTypeSms     = "sms"
	ChannelTypeIm      = "im"
	ChannelTypeTest    = "test"
)

// LegacyChannels 是 #15 之前只有字典代码、没有渠道配置的几个值：命中即按模拟投递处理，
// 保持老调用方（email/sms/im/test）可用。
var LegacyChannels = map[string]struct{}{
	ChannelTypeEmail: {},
	ChannelTypeSms:   {},
	ChannelTypeIm:    {},
	ChannelTypeTest:  {},
}
