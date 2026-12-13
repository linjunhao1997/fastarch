package model

import "time"

// MessageTemplateChannel 模板与发送渠道的绑定（t_message_template_channel）。
// 顺序即优先级：发送时不指定渠道，就取 sort 最小的那个。
// 这张表是纯关联，不需要软删除：模板更新时先清后插，整体覆盖。
type MessageTemplateChannel struct {
	Id          int64     `gorm:"column:id;primaryKey"`
	TemplateId  int64     `gorm:"column:template_id"`
	ChannelCode string    `gorm:"column:channel_code;size:64"`
	Sort        int       `gorm:"column:sort"`
	CreateTime  time.Time `gorm:"column:create_time"`
}

func (m *MessageTemplateChannel) TableName() string {
	return "t_message_template_channel"
}

// MessageTemplateChannelFields 是显式查询列清单（禁止 SELECT *）。
var MessageTemplateChannelFields = []string{
	MessageTemplateChannelColumnId, MessageTemplateChannelColumnTemplateId,
	MessageTemplateChannelColumnChannelCode, MessageTemplateChannelColumnSort,
	MessageTemplateChannelColumnCreateTime,
}
