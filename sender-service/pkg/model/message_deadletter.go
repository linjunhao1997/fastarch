package model

import "time"

// 死信原因：投递层「主动放弃」一条消息的三种情形。值同时进库与筛选下拉。
const (
	// DeadReasonRetryExhausted 自动重试已到上限，记录停在 failed，等人工决定是否重投。
	DeadReasonRetryExhausted = "retry_exhausted"
	// DeadReasonRecordMissing 队列里的 recordId 在库中找不到（记录被删或脏消息）。
	DeadReasonRecordMissing = "record_missing"
	// DeadReasonPayloadInvalid 消息体不是约定格式，连 recordId 都取不出来。
	DeadReasonPayloadInvalid = "payload_invalid"
	// DeadReasonChannelUnavailable 渠道不存在或已停用：改配置之前怎么重试都不会成功。
	DeadReasonChannelUnavailable = "channel_unavailable"
)

// 死信处理状态。
const (
	DeadStatusNew       = "new"       // 待处理
	DeadStatusRequeued  = "requeued"  // 已重投
	DeadStatusDiscarded = "discarded" // 已忽略
)

// MessageDeadLetter 投递异常（t_message_deadletter）：一次「投递层放弃」的留痕。
// 发送记录是「消息发到哪一步」，死信是「这条消息没人再管了」——异步投递里
// 没有调用方在等结果，失败若只写日志就等于凭空消失。
type MessageDeadLetter struct {
	Id            int64 `gorm:"column:id;primaryKey"`
	ApplicationId int64 `gorm:"column:application_id"`
	NamespaceId   int64 `gorm:"column:namespace_id"`
	// RecordId 关联发送记录；消息体非法或记录已删时为 0。
	RecordId int64  `gorm:"column:record_id"`
	Reason   string `gorm:"column:reason;size:32"`
	Error    string `gorm:"column:error;size:512"`
	Payload  string `gorm:"column:payload;size:4096"`
	Status   string `gorm:"column:status;size:16;default:new"`
	// RetryCount 进入异常前已自动重试的次数。
	RetryCount int `gorm:"column:retry_count;default:0"`
	// 关联记录的展示快照：记录被删后仍能看出坏在哪条通道、发给谁。
	Channel      string    `gorm:"column:channel;size:32"`
	Recipient    string    `gorm:"column:recipient;size:255"`
	TemplateCode string    `gorm:"column:template_code;size:64"`
	Version      int64     `gorm:"column:version"`
	IsDeleted    bool      `gorm:"column:is_deleted;default:false"`
	CreatedBy    string    `gorm:"column:created_by;size:64"`
	UpdatedBy    string    `gorm:"column:updated_by;size:64"`
	CreateTime   time.Time `gorm:"column:create_time"`
	UpdateTime   time.Time `gorm:"column:update_time"`
}

func (m *MessageDeadLetter) TableName() string {
	return "t_message_deadletter"
}

const (
	MessageDeadLetterColumnId           = "id"
	MessageDeadLetterColumnApplicationId = "application_id"
	MessageDeadLetterColumnNamespaceId  = "namespace_id"
	MessageDeadLetterColumnRecordId     = "record_id"
	MessageDeadLetterColumnReason       = "reason"
	MessageDeadLetterColumnError        = "error"
	MessageDeadLetterColumnPayload      = "payload"
	MessageDeadLetterColumnStatus       = "status"
	MessageDeadLetterColumnRetryCount   = "retry_count"
	MessageDeadLetterColumnChannel      = "channel"
	MessageDeadLetterColumnRecipient    = "recipient"
	MessageDeadLetterColumnTemplateCode = "template_code"
	MessageDeadLetterColumnVersion      = "version"
	MessageDeadLetterColumnIsDeleted    = "is_deleted"
	MessageDeadLetterColumnCreatedBy    = "created_by"
	MessageDeadLetterColumnUpdatedBy    = "updated_by"
	MessageDeadLetterColumnCreateTime   = "create_time"
	MessageDeadLetterColumnUpdateTime   = "update_time"
)

// MessageDeadLetterFields 是显式查询列清单（数据库红线：禁止 SELECT *）。
var MessageDeadLetterFields = []string{
	MessageDeadLetterColumnId, MessageDeadLetterColumnApplicationId, MessageDeadLetterColumnNamespaceId,
	MessageDeadLetterColumnRecordId, MessageDeadLetterColumnReason, MessageDeadLetterColumnError,
	MessageDeadLetterColumnPayload, MessageDeadLetterColumnStatus, MessageDeadLetterColumnRetryCount,
	MessageDeadLetterColumnChannel, MessageDeadLetterColumnRecipient, MessageDeadLetterColumnTemplateCode,
	MessageDeadLetterColumnVersion, MessageDeadLetterColumnIsDeleted,
	MessageDeadLetterColumnCreatedBy, MessageDeadLetterColumnUpdatedBy,
	MessageDeadLetterColumnCreateTime, MessageDeadLetterColumnUpdateTime,
}
