package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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
//
// 投递分两条路径：
//   - 配了 sender.mq.url：接口只落 pending 记录并把记录 id 投进 RabbitMQ，
//     由后台 worker 真正投递、失败按延迟队列分级重试（UseQueue 注入）；
//   - 没配队列：接口内同步投递（保持老行为，便于本地开发与单测）。
type MessageService struct {
	db            *gorm.DB
	applicationId int64
	// application 归属应用展示摘要（宿主固定应用的配置值，只读回填）。
	application *common_v1.ApplicationSummary
	// queue 是可选投递队列；nil 表示同步投递。
	queue Enqueuer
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

// UseQueue 打开异步投递路径：接口落库后只负责入队，真正投递交给 dispatch worker。
// 不调用则保持同步投递（老行为）。
func (s *MessageService) UseQueue(q Enqueuer) {
	s.queue = q
}

// SendMessage 发送消息：渲染模板（可选）→ 按渠道落 pending 记录（幂等）→ 入队或同步投递。
//
// 渠道选择：指定 channel 就只发它（必须在模板绑定集合内）；不指定且模板绑了渠道，
// 就按绑定顺序全部发一遍（fan-out，每个渠道一条记录、各自重试）。
// 返回首条记录；多渠道时其余记录在发送记录列表里可见。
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

	// 模板没绑渠道时不能悄悄退化成 test 模拟投递：那会留下「已发送」但实际没发出去。
	if templateCode != "" && len(templateChannels) == 0 && strings.TrimSpace(req.Channel) == "" {
		return nil, status.Errorf(codes.FailedPrecondition,
			"模板 %s 未绑定任何发送渠道，请先在消息模板里配置渠道", templateCode)
	}

	channels, err := targetChannelsForSend(ctx, s, nsId, templateChannels, strings.TrimSpace(req.Channel))
	if err != nil {
		return nil, err
	}

	records := make([]model.MessageRecord, 0, len(channels))
	for _, ch := range channels {
		rec, created, err := s.createRecord(ctx, nsId, operator, templateCode, content, req.Recipient, ch,
			dedupeOf(req.DedupeKey, ch), now)
		if err != nil {
			return nil, err
		}
		if created {
			s.enqueueOrDeliver(ctx, rec)
		}
		records = append(records, rec)
	}
	// 同步模式下投递已经发生，重读一次让返回值反映真实状态（异步模式多为 pending）。
	first := records[0]
	if fresh, ok := s.reloadRecord(ctx, first.Id); ok {
		first = fresh
	}
	return s.messageRecordToPb(ctx, first), nil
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

// groupKeyExpr 是发送记录的分组键：一次发送广播到 N 个渠道时，dedupe_key 落库形如
// "<业务键>:<渠道>"（见 dedupeOf），分组要把尾部渠道后缀去掉才折叠成一条；
// 无 dedupe_key 的手工发送用 'rec:<id>' 各自成组，避免被并成一条。
// 拼接/截取函数分方言（MySQL CONCAT/CHAR_LENGTH/LEFT，SQLite ||/length/substr，单测跑内存 SQLite）。
func groupKeyExpr(db *gorm.DB) string {
	dedupe := model.MessageRecordColumnDedupeKey
	id := model.MessageRecordColumnId
	channel := model.MessageRecordColumnChannel
	if db != nil && db.Dialector != nil && db.Dialector.Name() == "sqlite" {
		return fmt.Sprintf(
			"CASE WHEN %s IS NULL OR %s = '' THEN 'rec:' || %s "+
				"WHEN %s LIKE '%%:' || %s THEN substr(%s, 1, length(%s) - length(%s) - 1) "+
				"ELSE %s END",
			dedupe, dedupe, id, dedupe, channel, dedupe, dedupe, channel, dedupe)
	}
	return fmt.Sprintf(
		"CASE WHEN %s IS NULL OR %s = '' THEN CONCAT('rec:', %s) "+
			"WHEN %s LIKE CONCAT('%%:', %s) THEN LEFT(%s, CHAR_LENGTH(%s) - CHAR_LENGTH(%s) - 1) "+
			"ELSE %s END",
		dedupe, dedupe, id, dedupe, channel, dedupe, dedupe, channel, dedupe)
}

// groupKeyOf 用与 groupKeyExpr 相同的规则在 Go 侧算组键，用于把明细记录分桶。
func groupKeyOf(record model.MessageRecord) string {
	if record.DedupeKey == nil || *record.DedupeKey == "" {
		return fmt.Sprintf("rec:%d", record.Id)
	}
	suffix := ":" + record.Channel
	if record.Channel != "" && strings.HasSuffix(*record.DedupeKey, suffix) &&
		len(*record.DedupeKey) > len(suffix) {
		return strings.TrimSuffix(*record.DedupeKey, suffix)
	}
	return *record.DedupeKey
}

// ListMessages 发送记录分页列表（限当前数据命名空间，过滤已删除）。
//
// 按「消息组」分页：一次发布通知广播到 N 个渠道就是 N 条记录，逐条平铺会让人以为发了 N 次消息，
// 这里以 groupKeyExpr（业务幂等键，去掉尾部渠道后缀）为组键分页，组内各渠道状态回填到 channel_results。
// 状态/渠道过滤命中组内任一记录即返回整组（便于「只看失败」时不丢同组其它渠道）。
func (s *MessageService) ListMessages(ctx context.Context, req *sender_v1.ListMessagesRequest) (*sender_v1.ListMessagesResponse, error) {
	limit, offset := limitAndOffset(req.CurrentPage, req.PageSize)
	nsId := dataNamespaceId(ctx, 1)

	conditions := []string{
		model.MessageRecordColumnNamespaceId + " = ?",
		model.MessageRecordColumnIsDeleted + " = 0",
	}
	args := []any{nsId}
	if keyword := strings.TrimSpace(req.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		conditions = append(conditions, "("+model.MessageRecordColumnRecipient+" LIKE ? OR "+model.MessageRecordColumnTemplateCode+" LIKE ?)")
		args = append(args, like, like)
	}
	if req.SendStatus != "" {
		conditions = append(conditions, model.MessageRecordColumnSendStatus+" = ?")
		args = append(args, req.SendStatus)
	}
	if req.Channel != "" {
		conditions = append(conditions, model.MessageRecordColumnChannel+" = ?")
		args = append(args, req.Channel)
	}
	whereSQL := strings.Join(conditions, " AND ")
	// 无 dedupe_key 的手工发送各自成组，用 id 兜底，避免被并成一条。
	groupExpr := groupKeyExpr(s.db)
	table := (&model.MessageRecord{}).TableName()

	var total int64
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM (SELECT 1 FROM `%s` WHERE %s GROUP BY %s) AS grouped", table, whereSQL, groupExpr)
	if err := s.db.WithContext(ctx).Raw(countSQL, args...).Scan(&total).Error; err != nil {
		return nil, err
	}

	// 每组取 MAX(id) 作为代表行（id 单调递增，等于组内最新那条）。
	var reps []struct {
		RepId int64 `gorm:"column:rep_id"`
	}
	groupSQL := fmt.Sprintf("SELECT MAX(%s) AS rep_id FROM `%s` WHERE %s GROUP BY %s ORDER BY rep_id DESC LIMIT ? OFFSET ?",
		model.MessageRecordColumnId, table, whereSQL, groupExpr)
	if err := s.db.WithContext(ctx).Raw(groupSQL, append(args, limit, offset)...).Scan(&reps).Error; err != nil {
		return nil, err
	}
	if len(reps) == 0 {
		return &sender_v1.ListMessagesResponse{Page: pageOf(req.CurrentPage, req.PageSize, total)}, nil
	}
	repIDs := make([]int64, 0, len(reps))
	for _, rep := range reps {
		repIDs = append(repIDs, rep.RepId)
	}

	var records []model.MessageRecord
	if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
		Select(model.MessageRecordFields).
		Where(model.MessageRecordColumnId+" IN ?", repIDs).
		Order(model.MessageRecordColumnId + " DESC").
		Find(&records).Error; err != nil {
		return nil, err
	}

	// 组内明细一次查回：不受上面的状态/渠道/关键字过滤影响，组展示要看全部渠道。
	// 注意组键和 dedupe_key 不是一回事（前者去了尾部渠道后缀），必须按组键表达式匹配。
	keys := make([]string, 0, len(records))
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		key := groupKeyOf(record)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	details := make(map[string][]model.MessageRecord, len(keys))
	if len(keys) > 0 {
		var all []model.MessageRecord
		if err := s.db.WithContext(ctx).Model(&model.MessageRecord{}).
			Select(model.MessageRecordFields).
			Where(model.MessageRecordColumnNamespaceId+" = ?", nsId).
			Where(model.MessageRecordColumnIsDeleted+" = false").
			Where("("+groupExpr+") IN ?", keys).
			Order(model.MessageRecordColumnId + " ASC").
			Find(&all).Error; err != nil {
			return nil, err
		}
		for _, record := range all {
			key := groupKeyOf(record)
			details[key] = append(details[key], record)
		}
	}

	list := make([]*sender_v1.MessageRecord, 0, len(records))
	for _, record := range records {
		pb := s.messageRecordToPb(ctx, record)
		group := []model.MessageRecord{record}
		if items, ok := details[groupKeyOf(record)]; ok && len(items) > 0 {
			group = items
		}
		pb.ChannelResults = make([]*sender_v1.ChannelDelivery, 0, len(group))
		for _, item := range group {
			pb.ChannelResults = append(pb.ChannelResults, &sender_v1.ChannelDelivery{
				RecordId:   toString(item.Id),
				Channel:    item.Channel,
				SendStatus: item.SendStatus,
				RetryCount: int32(item.RetryCount),
				LastError:  item.LastError,
				UpdateTime: timestamppb.New(item.UpdateTime),
			})
		}
		list = append(list, pb)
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
		RetryCount:   int32(m.RetryCount),
		LastError:    m.LastError,
		Version:      m.Version,
		CreatedBy:    m.CreatedBy,
		UpdatedBy:    m.UpdatedBy,
		CreateTime:   timestamppb.New(m.CreateTime),
		UpdateTime:   timestamppb.New(m.UpdateTime),
		Application:  dataApplicationSummary(ctx, s.application),
	}
}
