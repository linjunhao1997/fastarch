package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	"sender-service/pkg/model"
)

var _ sender_v1.MessageServiceServer = (*MessageService)(nil)

// MessageService 发送消息并维护发送记录（消息中心，GLOSSARY），按数据命名空间隔离（ADR-0010）。
// 投递本期为模拟：创建记录 pending→sent 并记日志（真实渠道留给 #15）。
type MessageService struct {
	db            *gorm.DB
	applicationId int64
	// application 归属应用展示摘要（宿主固定应用的配置值，只读回填）。
	application *common_v1.ApplicationSummary
}

// NewMessageService 构建消息服务。application 为可选展示摘要：生产由 server 注入配置，
// 省略时响应不回填摘要（测试等场景保持向后兼容）。
func NewMessageService(db *gorm.DB, applicationId int64, application ...*common_v1.ApplicationSummary) *MessageService {
	s := &MessageService{db: db, applicationId: applicationId}
	if len(application) > 0 {
		s.application = application[0]
	}
	return s
}

// SendMessage 发送消息：渲染模板（可选）→ 落 pending 记录 → 按渠道真实投递 → 回写 sent/failed。
// 审计字段由服务端注入；数据归属按 namespace 隔离（ADR-0010），application_id 仅记宿主系统标记。
// 渠道 code 命中「发送渠道管理」里的配置就走真实投递；留空或命中历史字典值（email/sms/im/test）时
// 按模拟投递处理，保持老调用方可用。
func (s *MessageService) SendMessage(ctx context.Context, req *sender_v1.SendMessageRequest) (*sender_v1.MessageRecord, error) {
	now := time.Now()
	operator := operatorFromContext(ctx)
	nsId := dataNamespaceId(ctx, 1)

	templateCode := strings.TrimSpace(req.TemplateCode)
	content := req.Content
	var templateChannels []string
	if templateCode != "" {
		rendered, channels, err := s.renderByTemplate(ctx, nsId, templateCode, req.Variables)
		if err != nil {
			return nil, err
		}
		content = rendered
		templateChannels = channels
	}
	if strings.TrimSpace(content) == "" {
		return nil, status.Error(codes.InvalidArgument, "消息内容为空：请直接给 content，或提供 template_code + variables")
	}

	channelCode := strings.TrimSpace(req.Channel)
	// 模板绑了渠道：不指定就用第一个（优先级最高的），指定了必须在内，避免模板被发到没授权的出口。
	if len(templateChannels) > 0 {
		if channelCode == "" {
			channelCode = templateChannels[0]
		} else if !containsString(templateChannels, channelCode) {
			return nil, status.Errorf(codes.InvalidArgument,
				"渠道 %s 不在模板可用渠道内（可用：%s）", channelCode, strings.Join(templateChannels, "、"))
		}
	}
	if channelCode == "" {
		channelCode = model.ChannelTypeTest
	}
	record := model.MessageRecord{
		Id:            krand.NewID(),
		ApplicationId: s.applicationId,
		NamespaceId:   nsId,
		Recipient:     req.Recipient,
		TemplateCode:  templateCode,
		Content:       content,
		Channel:       channelCode,
		SendStatus:    model.SendStatusPending,
		Version:       1,
		CreatedBy:     operator,
		UpdatedBy:     operator,
		CreateTime:    now,
		UpdateTime:    now,
	}
	// 事务内只落库：先创建 pending 记录，投递属外部 IO，必须放在事务外（宪法 XIV 4.3）。
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Select(model.MessageRecordFields).Create(&record).Error
	}); err != nil {
		slog.Warn("send message failed", "record_id", record.Id, "error", err)
		return nil, err
	}

	status, failReason := model.SendStatusSent, ""
	ch, found, err := s.findChannelByCode(ctx, nsId, channelCode)
	if err != nil {
		return nil, err
	}
	if _, deliverable := model.DeliverableChannelTypes[ch.Type]; found && deliverable {
		if derr := deliverWebhook(ctx, ch, content, req.Recipient); derr != nil {
			status, failReason = model.SendStatusFailed, clipString(derr.Error(), 500)
		}
	}

	record.SendStatus = status
	record.FailReason = failReason
	record.Version = 2
	record.UpdatedBy = operator
	record.UpdateTime = time.Now()
	if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, record.Id).
		Updates(map[string]any{
			model.MessageRecordColumnSendStatus: record.SendStatus,
			model.MessageRecordColumnFailReason: record.FailReason,
			model.MessageRecordColumnVersion:    record.Version,
			model.MessageRecordColumnUpdatedBy:  record.UpdatedBy,
			model.MessageRecordColumnUpdateTime: record.UpdateTime,
		}).Error; err != nil {
		slog.Warn("update record status failed", "record_id", record.Id, "error", err)
		return nil, err
	}
	slog.Info("deliver message",
		"domain", "sender-service", "record_id", record.Id,
		"channel", record.Channel, "status", record.SendStatus, "fail_reason", record.FailReason)
	return s.messageRecordToPb(ctx, record), nil
}

// renderByTemplate 读模板并按 variables 渲染，同时带出模板绑定的渠道（按优先级）。
// 缺变量直接报错，避免发出半截内容。
func (s *MessageService) renderByTemplate(ctx context.Context, nsId int64, code string, vars map[string]string) (string, []string, error) {
	var tpl model.MessageTemplate
	err := s.db.WithContext(ctx).
		Select(model.MessageTemplateFields).
		Where(model.MessageTemplateColumnNamespaceId, nsId).
		Where(model.MessageTemplateColumnCode, code).
		Where(model.MessageTemplateColumnIsDeleted, false).
		First(&tpl).Error
	if err != nil {
		return "", nil, translateNotFound(err, ErrTemplateNotFound)
	}
	rendered, err := renderTemplate(tpl.Content, vars)
	if err != nil {
		return "", nil, err
	}
	channels, err := templateChannelsOf(s.db, ctx, []int64{tpl.Id})
	if err != nil {
		return "", nil, err
	}
	return rendered, channels[tpl.Id], nil
}

// containsString 判断 codes 里是否含 target（渠道数量很少，线性查找足够）。
func containsString(codes []string, target string) bool {
	for _, c := range codes {
		if c == target {
			return true
		}
	}
	return false
}

// findChannelByCode 按 code 找启用中的渠道；历史字典值（email/sms/im/test）视为「模拟投递」不查库。
func (s *MessageService) findChannelByCode(ctx context.Context, nsId int64, code string) (model.MessageChannel, bool, error) {
	if _, legacy := model.LegacyChannels[code]; legacy {
		return model.MessageChannel{}, false, nil
	}
	var ch model.MessageChannel
	err := s.db.WithContext(ctx).
		Select(model.MessageChannelFields).
		Where(model.MessageChannelColumnNamespaceId, nsId).
		Where(model.MessageChannelColumnCode, code).
		Where(model.MessageChannelColumnIsDeleted, false).
		First(&ch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.MessageChannel{}, false, status.Errorf(codes.InvalidArgument, "发送渠道不存在：%s", code)
	}
	if err != nil {
		return model.MessageChannel{}, false, err
	}
	if !ch.Enabled {
		return model.MessageChannel{}, false, status.Errorf(codes.FailedPrecondition, "发送渠道已停用：%s", code)
	}
	return ch, true, nil
}

// GetMessage 获取发送记录（限当前数据命名空间，跨命名空间按不存在处理；过滤已删除）。
func (s *MessageService) GetMessage(ctx context.Context, req *common_v1.GetRequest) (*sender_v1.MessageRecord, error) {
	nsId := dataNamespaceId(ctx, 1)
	var record model.MessageRecord
	err := s.db.WithContext(ctx).
		Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId, req.Id).
		Where(model.MessageRecordColumnNamespaceId, nsId).
		Where(model.MessageRecordColumnIsDeleted, false).
		First(&record).Error
	if err != nil {
		return nil, translateNotFound(err, ErrMessageNotFound)
	}
	return s.messageRecordToPb(ctx, record), nil
}

// ListMessages 发送记录分页列表（限当前数据命名空间，过滤已删除）。
func (s *MessageService) ListMessages(ctx context.Context, req *sender_v1.ListMessagesRequest) (*sender_v1.ListMessagesResponse, error) {
	limit, offset := limitAndOffset(req.CurrentPage, req.PageSize)
	nsId := dataNamespaceId(ctx, 1)
	build := func() *gorm.DB {
		q := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
			Where(model.MessageRecordColumnNamespaceId, nsId).
			Where(model.MessageRecordColumnIsDeleted, false)
		if keyword := strings.TrimSpace(req.Keyword); keyword != "" {
			like := "%" + keyword + "%"
			q = q.Where("("+model.MessageRecordColumnRecipient+" LIKE ? OR "+model.MessageRecordColumnTemplateCode+" LIKE ?)", like, like)
		}
		if req.SendStatus != "" {
			q = q.Where(model.MessageRecordColumnSendStatus, req.SendStatus)
		}
		return q
	}
	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, err
	}
	var records []model.MessageRecord
	if err := build().
		Select(model.MessageRecordFields).
		Order(model.MessageRecordColumnCreateTime + " DESC").
		Limit(limit).Offset(offset).
		Find(&records).Error; err != nil {
		return nil, err
	}
	list := make([]*sender_v1.MessageRecord, 0, len(records))
	for _, r := range records {
		list = append(list, s.messageRecordToPb(ctx, r))
	}
	return &sender_v1.ListMessagesResponse{
		Page:    pageOf(req.CurrentPage, req.PageSize, total),
		Records: list,
	}, nil
}

// DeleteMessage 删除发送记录（业务型模型：软删除 + 审计字段 + 名称字段加后缀）。
func (s *MessageService) DeleteMessage(ctx context.Context, req *common_v1.GetRequest) (*emptypb.Empty, error) {
	nsId := dataNamespaceId(ctx, 1)
	var record model.MessageRecord
	if err := s.db.WithContext(ctx).
		Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId, req.Id).
		Where(model.MessageRecordColumnNamespaceId, nsId).
		Where(model.MessageRecordColumnIsDeleted, false).
		First(&record).Error; err != nil {
		return nil, translateNotFound(err, ErrMessageNotFound)
	}
	now := time.Now()
	// 发送记录无唯一键业务名称字段，软删除只需 is_deleted + 审计字段 + 版本递增；
	// 不改写 recipient（它是业务数据，加后缀会污染留痕）。
	updates := map[string]any{
		model.MessageRecordColumnIsDeleted:  true,
		model.MessageRecordColumnUpdateTime: now,
		model.MessageRecordColumnUpdatedBy:  operatorFromContext(ctx),
		model.MessageRecordColumnVersion:    record.Version + 1,
	}
	result := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Where(model.MessageRecordColumnId, record.Id).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrMessageNotFound
	}
	return &emptypb.Empty{}, nil
}

func (s *MessageService) messageRecordToPb(ctx context.Context, m model.MessageRecord) *sender_v1.MessageRecord {
	return &sender_v1.MessageRecord{
		Id:           toString(m.Id),
		Recipient:    m.Recipient,
		TemplateCode: m.TemplateCode,
		Content:      m.Content,
		Channel:      m.Channel,
		SendStatus:   m.SendStatus,
		FailReason:   m.FailReason,
		Version:      m.Version,
		CreatedBy:    m.CreatedBy,
		UpdatedBy:    m.UpdatedBy,
		CreateTime:   timestamppb.New(m.CreateTime),
		UpdateTime:   timestamppb.New(m.UpdateTime),
		Application:  dataApplicationSummary(ctx, s.application),
	}
}
