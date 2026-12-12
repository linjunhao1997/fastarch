package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/go-dev-frame/sponge/pkg/krand"
	common_v1 "github.com/linjunhao1997/idl/pb/common"
	iam_v1 "github.com/linjunhao1997/idl/pb/iam"
	"github.com/spf13/cast"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	"iam-service/pkg/auth"
	"iam-service/pkg/helper"
	"iam-service/pkg/model"
)

type NamespaceService struct {
	db *gorm.DB
}

var _ iam_v1.NamespaceServiceServer = (*NamespaceService)(nil)

func NewNamespaceService(db *gorm.DB) *NamespaceService {
	return &NamespaceService{db: db}
}

func namespaceToPb(ns model.Namespace) *iam_v1.Namespace {
	return &iam_v1.Namespace{
		Id:         cast.ToString(ns.Id),
		Code:       ns.Code,
		Type:       ns.Type,
		Name:       ns.Name,
		Status:     ns.Status,
		Version:    ns.Version,
		CreatedBy:  ns.CreatedBy,
		UpdatedBy:  ns.UpdatedBy,
		CreateTime: timestamppb.New(ns.CreateTime),
		UpdateTime: timestamppb.New(ns.UpdateTime),
	}
}

// CreateNamespace 创建数据命名空间（admin-only）。code 全局唯一、创建后不可变。
func (s *NamespaceService) CreateNamespace(ctx context.Context, request *iam_v1.CreateNamespaceRequest) (*iam_v1.Namespace, error) {
	if err := requireAdminOperator(ctx); err != nil {
		return nil, ErrNamespaceAdminRequired
	}
	code := strings.TrimSpace(request.Code)
	var count int64
	if err := s.db.WithContext(ctx).Model(model.Namespace{}).
		Where(model.NamespaceColumnCode, code).Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrNamespaceCodeDuplicated
	}
	nsType := request.Type
	if nsType == "" {
		nsType = model.NamespaceTypeOrganization
	}
	status := request.Status
	if status == "" {
		status = model.StatusEnabled
	}
	operator := cast.ToString(auth.GetAccountId(ctx))
	now := time.Now()
	ns := model.Namespace{
		Id:         krand.NewID(),
		Code:       code,
		Type:       nsType,
		Name:       request.Name,
		Status:     status,
		Version:    1,
		CreatedBy:  operator,
		UpdatedBy:  operator,
		CreateTime: now,
		UpdateTime: now,
	}
	if err := s.db.WithContext(ctx).Select(model.NamespaceFields).Create(&ns).Error; err != nil {
		slog.Warn("create namespace failed", "code", code, "error", err)
		return nil, err
	}
	nsPb := namespaceToPb(ns)
	return nsPb, nil
}

// GetNamespace 查询详情（需登录态）。
func (s *NamespaceService) GetNamespace(ctx context.Context, request *common_v1.GetRequest) (*iam_v1.Namespace, error) {
	var ns model.Namespace
	err := s.db.WithContext(ctx).Select(model.NamespaceFields).
		Where(model.NamespaceColumnId, request.Id).First(&ns).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNamespaceNotFound
		}
		return nil, err
	}
	pb := namespaceToPb(ns)
	return pb, nil
}

// ListNamespaces 列表（需登录态）。
func (s *NamespaceService) ListNamespaces(ctx context.Context, request *iam_v1.ListNamespacesRequest) (*iam_v1.ListNamespacesResponse, error) {
	query := s.db.WithContext(ctx).Model(model.Namespace{})
	if request.Keyword != "" {
		query = query.Where(model.NamespaceColumnName+" LIKE ? OR "+model.NamespaceColumnCode+" LIKE ?",
			"%"+request.Keyword+"%", "%"+request.Keyword+"%")
	}
	if request.Type != "" {
		query = query.Where(model.NamespaceColumnType, request.Type)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return nil, err
	}
	limit, offset := helper.GetLimitAndOffset(request.CurrentPage, request.PageSize)
	var namespaces []model.Namespace
	err := query.Select(model.NamespaceFields).
		Order(model.NamespaceColumnId + " ASC").
		Offset(offset).
		Limit(limit).
		Find(&namespaces).Error
	if err != nil {
		return nil, err
	}
	list := make([]*iam_v1.Namespace, 0, len(namespaces))
	for i := range namespaces {
		list = append(list, func() *iam_v1.Namespace { pb := namespaceToPb(namespaces[i]); return pb }())
	}
	return &iam_v1.ListNamespacesResponse{
		Page:       helper.GetPage(request.CurrentPage, request.PageSize, count),
		Namespaces: list,
	}, nil
}

// UpdateNamespace 修改展示名/状态（admin-only，乐观锁）。code/type 创建后不可变。
func (s *NamespaceService) UpdateNamespace(ctx context.Context, request *iam_v1.UpdateNamespaceRequest) (*emptypb.Empty, error) {
	if err := requireAdminOperator(ctx); err != nil {
		return nil, ErrNamespaceAdminRequired
	}
	var ns model.Namespace
	err := s.db.WithContext(ctx).Select(model.NamespaceFields).
		Where(model.NamespaceColumnId+" = ? AND "+model.NamespaceColumnVersion+" = ?", request.Id, request.Version).
		First(&ns).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var exists int64
			if err := s.db.WithContext(ctx).Model(model.Namespace{}).
				Where(model.NamespaceColumnId, request.Id).Count(&exists).Error; err != nil {
				return nil, err
			}
			if exists == 0 {
				return nil, ErrNamespaceNotFound
			}
			return nil, ErrNamespaceUpdateBusy
		}
		return nil, err
	}
	updates := map[string]any{
		model.NamespaceColumnVersion:   ns.Version + 1,
		model.NamespaceColumnUpdatedBy: cast.ToString(auth.GetAccountId(ctx)),
		model.NamespaceColumnUpdateTime: time.Now(),
	}
	if request.Name != "" {
		updates[model.NamespaceColumnName] = request.Name
	}
	if request.Status != "" {
		updates[model.NamespaceColumnStatus] = request.Status
	}
	if err := s.db.WithContext(ctx).Model(model.Namespace{}).
		Where(model.NamespaceColumnId, ns.Id).Updates(updates).Error; err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// DeleteNamespace 删除（admin-only）。有用户绑定时拒绝，防止产生悬空 claim。
func (s *NamespaceService) DeleteNamespace(ctx context.Context, request *common_v1.GetRequest) (*emptypb.Empty, error) {
	if err := requireAdminOperator(ctx); err != nil {
		return nil, ErrNamespaceAdminRequired
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(model.RUserNamespace{}).
		Where(model.RUserNamespaceColumnNamespaceId, request.Id).Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, ErrNamespaceReferenced
	}
	if err := s.db.WithContext(ctx).Where(model.NamespaceColumnId, request.Id).
		Delete(&model.Namespace{}).Error; err != nil {
		return nil, err
	}
	// 物理删除审计日志（宪法 XIV.2：操作人 + 被删记录标识）
	slog.Info("namespace deleted", "operator", auth.GetAccountId(ctx), "namespace_id", request.Id)
	return &emptypb.Empty{}, nil
}

