package service

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
	grpc_codes "google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	"sender-service/pkg/model"
)

var _ sender_v1.TemplateServiceServer = (*TemplateService)(nil)

// TemplateService 消息模板 CRUD（GLOSSARY 消息模板），按数据命名空间隔离（ADR-0010）。
type TemplateService struct {
	db            *gorm.DB
	applicationId int64
	// application 归属应用展示摘要（宿主固定应用的配置值，只读回填）。
	application *common_v1.ApplicationSummary
}

// NewTemplateService 构建模板服务。application 为可选展示摘要：生产由 server 注入配置，
// 省略时响应不回填摘要（测试等场景保持向后兼容）。
func NewTemplateService(db *gorm.DB, applicationId int64, application ...*common_v1.ApplicationSummary) *TemplateService {
	s := &TemplateService{db: db, applicationId: applicationId}
	if len(application) > 0 {
		s.application = application[0]
	}
	return s
}

func (s *TemplateService) CreateTemplate(ctx context.Context, req *sender_v1.CreateTemplateRequest) (*sender_v1.MessageTemplate, error) {
	now := time.Now()
	operator := operatorFromContext(ctx)
	nsId := dataNamespaceId(ctx, 1)
	tpl := model.MessageTemplate{
		Id:            krand.NewID(),
		ApplicationId: s.applicationId,
		NamespaceId:   nsId,
		Code:          req.Code,
		Name:          req.Name,
		Content:       req.Content,
		Remark:        req.Remark,
		Version:       1,
		CreatedBy:     operator,
		UpdatedBy:     operator,
		CreateTime:    now,
		UpdateTime:    now,
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.MessageTemplate{}).
			Where(model.MessageTemplateColumnNamespaceId, nsId).
			Where(model.MessageTemplateColumnCode, req.Code).
			Where(model.MessageTemplateColumnIsDeleted, false).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrTemplateCodeDuplicated
		}
		if err := tx.Select(model.MessageTemplateFields).Create(&tpl).Error; err != nil {
			return err
		}
		return saveTemplateChannels(tx, nsId, tpl.Id, req.Channels, now)
	})
	if err != nil {
		slog.Warn("create template failed", "code", req.Code, "error", err)
		return nil, err
	}
	out := s.templateToPb(ctx, tpl)
	out.Channels = normalizeChannelCodes(req.Channels)
	return out, nil
}

func (s *TemplateService) GetTemplate(ctx context.Context, req *common_v1.GetRequest) (*sender_v1.MessageTemplate, error) {
	nsId := dataNamespaceId(ctx, 1)
	var tpl model.MessageTemplate
	err := s.db.WithContext(ctx).
		Select(model.MessageTemplateFields).
		Where(model.MessageTemplateColumnId, req.Id).
		Where(model.MessageTemplateColumnNamespaceId, nsId).
		Where(model.MessageTemplateColumnIsDeleted, false).
		First(&tpl).Error
	if err != nil {
		return nil, translateNotFound(err, ErrTemplateNotFound)
	}
	pb := s.templateToPb(ctx, tpl)
	if codesMap, cerr := templateChannelsOf(s.db, ctx, []int64{tpl.Id}); cerr != nil {
		return nil, cerr
	} else {
		pb.Channels = codesMap[tpl.Id]
	}
	return pb, nil
}

func (s *TemplateService) ListTemplates(ctx context.Context, req *sender_v1.ListTemplatesRequest) (*sender_v1.ListTemplatesResponse, error) {
	limit, offset := limitAndOffset(req.CurrentPage, req.PageSize)
	nsId := dataNamespaceId(ctx, 1)
	build := func() *gorm.DB {
		q := s.db.WithContext(ctx).Model(&model.MessageTemplate{}).
			Where(model.MessageTemplateColumnNamespaceId, nsId).
			Where(model.MessageTemplateColumnIsDeleted, false)
		if keyword := strings.TrimSpace(req.Keyword); keyword != "" {
			like := "%" + keyword + "%"
			q = q.Where("("+model.MessageTemplateColumnCode+" LIKE ? OR "+model.MessageTemplateColumnName+" LIKE ?)", like, like)
		}
		return q
	}
	var total int64
	if err := build().Count(&total).Error; err != nil {
		return nil, err
	}
	var list []model.MessageTemplate
	if err := build().
		Select(model.MessageTemplateFields).
		Order(model.MessageTemplateColumnId + " ASC").
		Limit(limit).Offset(offset).
		Find(&list).Error; err != nil {
		return nil, err
	}
	out := make([]*sender_v1.MessageTemplate, 0, len(list))
	ids := make([]int64, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.Id)
	}
	channelMap, err := templateChannelsOf(s.db, ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, m := range list {
		pb := s.templateToPb(ctx, m)
		pb.Channels = channelMap[m.Id]
		out = append(out, pb)
	}
	return &sender_v1.ListTemplatesResponse{
		Page:      pageOf(req.CurrentPage, req.PageSize, total),
		Templates: out,
	}, nil
}

func (s *TemplateService) UpdateTemplate(ctx context.Context, req *sender_v1.UpdateTemplateRequest) (*emptypb.Empty, error) {
	nsId := dataNamespaceId(ctx, 1)
	var tpl model.MessageTemplate
	if err := s.db.WithContext(ctx).
		Select(model.MessageTemplateFields).
		Where(model.MessageTemplateColumnId, req.Id).
		Where(model.MessageTemplateColumnNamespaceId, nsId).
		Where(model.MessageTemplateColumnIsDeleted, false).
		First(&tpl).Error; err != nil {
		return nil, translateNotFound(err, ErrTemplateNotFound)
	}

	updates := map[string]any{}
	if req.Code != "" && req.Code != tpl.Code {
		var count int64
		if err := s.db.WithContext(ctx).Model(&model.MessageTemplate{}).
			Where(model.MessageTemplateColumnNamespaceId, nsId).
			Where(model.MessageTemplateColumnCode, req.Code).
			Where(model.MessageTemplateColumnIsDeleted, false).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if count > 0 {
			return nil, ErrTemplateCodeDuplicated
		}
		updates[model.MessageTemplateColumnCode] = req.Code
	}
	if req.Name != "" {
		updates[model.MessageTemplateColumnName] = req.Name
	}
	if req.Content != "" {
		updates[model.MessageTemplateColumnContent] = req.Content
	}
	if req.Remark != "" {
		updates[model.MessageTemplateColumnRemark] = req.Remark
	}
	updates[model.MessageTemplateColumnUpdateTime] = time.Now()
	updates[model.MessageTemplateColumnUpdatedBy] = operatorFromContext(ctx)
	updates[model.MessageTemplateColumnVersion] = gorm.Expr(model.MessageTemplateColumnVersion + " + 1")

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.MessageTemplate{}).
			Where(model.MessageTemplateColumnId, req.Id).
			Where(model.MessageTemplateColumnNamespaceId, nsId).
			Where(model.MessageTemplateColumnVersion, req.Version).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrUpdateTemplateBusy
		}
		// 传了渠道就整体覆盖（多选是权威值），不传则保持原有绑定不动，避免老调用方误清空。
		return saveTemplateChannels(tx, nsId, req.Id, req.Channels, time.Now())
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *TemplateService) DeleteTemplate(ctx context.Context, req *common_v1.GetRequest) (*emptypb.Empty, error) {
	nsId := dataNamespaceId(ctx, 1)
	var tpl model.MessageTemplate
	if err := s.db.WithContext(ctx).
		Select(model.MessageTemplateFields).
		Where(model.MessageTemplateColumnId, req.Id).
		Where(model.MessageTemplateColumnNamespaceId, nsId).
		Where(model.MessageTemplateColumnIsDeleted, false).
		First(&tpl).Error; err != nil {
		return nil, translateNotFound(err, ErrTemplateNotFound)
	}
	now := time.Now()
	suffix := "(已删除_" + now.Format("20060102150405.000") + ")"
	updates := map[string]any{
		model.MessageTemplateColumnIsDeleted:  true,
		model.MessageTemplateColumnCode:       tpl.Code + suffix,
		model.MessageTemplateColumnUpdateTime: now,
		model.MessageTemplateColumnUpdatedBy:  operatorFromContext(ctx),
		model.MessageTemplateColumnVersion:    tpl.Version + 1,
	}
	result := s.db.WithContext(ctx).Model(&model.MessageTemplate{}).
		Where(model.MessageTemplateColumnId, req.Id).
		Where(model.MessageTemplateColumnNamespaceId, nsId).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrTemplateNotFound
	}
	return &emptypb.Empty{}, nil
}

func (s *TemplateService) templateToPb(ctx context.Context, m model.MessageTemplate) *sender_v1.MessageTemplate {
	return &sender_v1.MessageTemplate{
		Id:          toString(m.Id),
		Code:        m.Code,
		Name:        m.Name,
		Content:     m.Content,
		Remark:      m.Remark,
		Version:     m.Version,
		CreatedBy:   m.CreatedBy,
		UpdatedBy:   m.UpdatedBy,
		CreateTime:  timestamppb.New(m.CreateTime),
		UpdateTime:  timestamppb.New(m.UpdateTime),
		Application: dataApplicationSummary(ctx, s.application),
	}
}

// templateChannelsOf 批量查模板绑定的渠道（按 sort 升序，首位即默认渠道），避免列表 N+1。
func templateChannelsOf(db *gorm.DB, ctx context.Context, templateIds []int64) (map[int64][]string, error) {
	out := make(map[int64][]string, len(templateIds))
	if len(templateIds) == 0 {
		return out, nil
	}
	var rows []model.MessageTemplateChannel
	if err := db.WithContext(ctx).
		Select(model.MessageTemplateChannelFields).
		Where(model.MessageTemplateChannelColumnTemplateId+" IN ?", templateIds).
		Order(model.MessageTemplateChannelColumnSort + " ASC").
		Order(model.MessageTemplateChannelColumnId + " ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.TemplateId] = append(out[r.TemplateId], r.ChannelCode)
	}
	return out, nil
}

// normalizeChannelCodes 去空、去重并保持传入顺序（顺序即优先级）。
func normalizeChannelCodes(codes []string) []string {
	out := make([]string, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, c := range codes {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, ok := seen[c]; ok {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	return out
}

// ensureChannelsExist 校验渠道 code 都在当前命名空间存在（未删除），否则报 InvalidArgument。
func ensureChannelsExist(tx *gorm.DB, nsId int64, codes []string) error {
	var exist []string
	if err := tx.Model(&model.MessageChannel{}).
		Where(model.MessageChannelColumnNamespaceId, nsId).
		Where(model.MessageChannelColumnIsDeleted, false).
		Where(model.MessageChannelColumnCode+" IN ?", codes).
		Pluck(model.MessageChannelColumnCode, &exist).Error; err != nil {
		return err
	}
	ok := make(map[string]struct{}, len(exist))
	for _, c := range exist {
		ok[c] = struct{}{}
	}
	for _, c := range codes {
		if _, found := ok[c]; !found {
			return status.Errorf(grpc_codes.InvalidArgument, "发送渠道不存在：%s", c)
		}
	}
	return nil
}

// saveTemplateChannels 整体覆盖模板的可用渠道（先清后插）。codes 为空表示不改动绑定，
// 这样不传 channels 的老调用方不会把已有绑定清空。
func saveTemplateChannels(tx *gorm.DB, nsId int64, templateId int64, codes []string, now time.Time) error {
	codes = normalizeChannelCodes(codes)
	if len(codes) == 0 {
		return nil
	}
	if err := ensureChannelsExist(tx, nsId, codes); err != nil {
		return err
	}
	if err := tx.Where(model.MessageTemplateChannelColumnTemplateId, templateId).
		Delete(&model.MessageTemplateChannel{}).Error; err != nil {
		return err
	}
	rows := make([]model.MessageTemplateChannel, 0, len(codes))
	for i, code := range codes {
		rows = append(rows, model.MessageTemplateChannel{
			TemplateId:  templateId,
			ChannelCode: code,
			Sort:        i,
			CreateTime:  now,
		})
	}
	return tx.Select(model.MessageTemplateChannelFields).Create(&rows).Error
}

