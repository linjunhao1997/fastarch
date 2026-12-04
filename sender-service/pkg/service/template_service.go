package service

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	sender_v1 "github.com/linjunhao1997/idl/pb/sender"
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
		return tx.Select(model.MessageTemplateFields).Create(&tpl).Error
	})
	if err != nil {
		slog.Warn("create template failed", "code", req.Code, "error", err)
		return nil, err
	}
	return s.templateToPb(ctx, tpl), nil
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
	return s.templateToPb(ctx, tpl), nil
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
	for _, m := range list {
		out = append(out, s.templateToPb(ctx, m))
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

	result := s.db.WithContext(ctx).Model(&model.MessageTemplate{}).
		Where(model.MessageTemplateColumnId, req.Id).
		Where(model.MessageTemplateColumnNamespaceId, nsId).
		Where(model.MessageTemplateColumnVersion, req.Version).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrUpdateTemplateBusy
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
