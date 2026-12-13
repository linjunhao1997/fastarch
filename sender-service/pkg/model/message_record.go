package model

import "time"

// MessageRecord 发送记录（t_message_record）：一次消息投递的留痕，承载接收对象、
// 所用模板、渠道与投递状态（GLOSSARY 消息中心）。按数据命名空间隔离（ADR-0010，
// namespace_id）；application_id 是 sender 固定系统标记，不参与数据隔离。
// 删除策略: 业务型（软删除 + 审计字段 + 名称字段加删除时间戳后缀规避唯一键冲突）。
type MessageRecord struct {
	Id            int64     `gorm:"column:id;primaryKey"`
	ApplicationId int64     `gorm:"column:application_id"`
	NamespaceId   int64     `gorm:"column:namespace_id"`
	Recipient     string    `gorm:"column:recipient;size:255"`
	TemplateCode  string    `gorm:"column:template_code;size:64"`
	Content       string    `gorm:"column:content;size:4096"`
	Channel       string    `gorm:"column:channel;size:32"`
	SendStatus    string    `gorm:"column:send_status;size:16;default:pending"`
	FailReason    string    `gorm:"column:fail_reason;size:512"`
	// DedupeKey 是幂等键（namespace 内唯一）：同一业务事件重投时靠它挡住重复消息。
	// 允许为 NULL：不需要幂等的调用不写这一列。
	DedupeKey *string `gorm:"column:dedupe_key;size:128"`
	// RetryCount / NextRetryAt 是后台重试的调度状态：进度存在库里，队列只负责触发。
	RetryCount  int        `gorm:"column:retry_count;default:0"`
	NextRetryAt *time.Time `gorm:"column:next_retry_at"`
	// LastError 保留最近一次失败原因（成功后不清），失败原因另有一份在 FailReason。
	LastError string    `gorm:"column:last_error;size:512"`
	Version   int64     `gorm:"column:version"`
	IsDeleted bool      `gorm:"column:is_deleted;default:false"`
	CreatedBy string    `gorm:"column:created_by;size:64"`
	UpdatedBy string    `gorm:"column:updated_by;size:64"`
	CreateTime time.Time `gorm:"column:create_time"`
	UpdateTime time.Time `gorm:"column:update_time"`
}

func (m *MessageRecord) TableName() string {
	return "t_message_record"
}

// MessageRecordFields 是显式查询列清单（数据库红线：禁止 SELECT *）。
var MessageRecordFields = []string{
	MessageRecordColumnId, MessageRecordColumnApplicationId, MessageRecordColumnNamespaceId,
	MessageRecordColumnRecipient,
	MessageRecordColumnTemplateCode, MessageRecordColumnContent, MessageRecordColumnChannel,
	MessageRecordColumnSendStatus, MessageRecordColumnVersion, MessageRecordColumnIsDeleted,
	MessageRecordColumnDedupeKey, MessageRecordColumnRetryCount, MessageRecordColumnNextRetryAt,
	MessageRecordColumnLastError, MessageRecordColumnFailReason,
	MessageRecordColumnCreatedBy, MessageRecordColumnUpdatedBy,
	MessageRecordColumnCreateTime, MessageRecordColumnUpdateTime,
}
