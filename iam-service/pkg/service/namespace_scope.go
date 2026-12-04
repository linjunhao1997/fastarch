package service

import (
	"context"
	"errors"
	"strings"

	"iam-service/pkg/auth"
	"iam-service/pkg/model"

	common_v1 "github.com/linjunhao1997/idl/pb/common"
	"github.com/spf13/cast"
	"gorm.io/gorm"
)

// ResolveDataNamespaceByCode 导出构造 namespaceCode 解析器（供 server 注入拦截器）。
func ResolveDataNamespaceByCode(db *gorm.DB) auth.NamespaceResolver {
	return func(ctx context.Context, code string) (int64, error) {
		if strings.TrimSpace(code) == "" {
			return 0, ErrNamespaceNotFoundForScope
		}
		var ns model.Namespace
		err := db.WithContext(ctx).
			Select(model.NamespaceFields).
			Where(model.NamespaceColumnCode, code).
			Where(model.NamespaceColumnStatus, model.StatusEnabled).
			First(&ns).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return 0, ErrNamespaceNotFoundForScope
			}
			return 0, err
		}
		return ns.Id, nil
	}
}

// loadAdmittedNamespaceIds 返回用户可访问的数据命名空间 id 集合（JWT claim 用）：
// 仅取 t_r_user_namespace 显式绑定；去重、排除 <=0 的脏值。
// admin 的绑定业务上不用于校验（拦截器旁路），此处仍如实返回其真实集合。
func loadAdmittedNamespaceIds(ctx context.Context, db *gorm.DB, userId int64) ([]int64, error) {
	seen := make(map[int64]struct{})
	ids := make([]int64, 0, 4)
	var bindings []model.RUserNamespace
	if err := db.WithContext(ctx).
		Where(model.RUserNamespaceColumnUserId+" = ?", userId).
		Select(model.RUserNamespaceFields).
		Find(&bindings).Error; err != nil {
		return nil, err
	}
	for _, binding := range bindings {
		if binding.NamespaceId <= 0 {
			continue
		}
		if _, exists := seen[binding.NamespaceId]; exists {
			continue
		}
		seen[binding.NamespaceId] = struct{}{}
		ids = append(ids, binding.NamespaceId)
	}
	return ids, nil
}

// loadAdmittedNamespaceSummaries 返回用户可切换的数据命名空间摘要（数据范围下拉数据源）。
// admin 返回全部启用 namespace；非 admin 只列绑定集合。
func loadAdmittedNamespaceSummaries(ctx context.Context, db *gorm.DB, userId int64, isAdmin bool) ([]*common_v1.NamespaceSummary, error) {
	if isAdmin {
		var namespaces []model.Namespace
		if err := db.WithContext(ctx).
			Select(model.NamespaceFields).
			Where(model.NamespaceColumnStatus, model.StatusEnabled).
			Order(model.NamespaceColumnId + " ASC").
			Find(&namespaces).Error; err != nil {
			return nil, err
		}
		out := make([]*common_v1.NamespaceSummary, 0, len(namespaces))
		for i := range namespaces {
			out = append(out, namespaceSummaryFromModel(&namespaces[i]))
		}
		return out, nil
	}
	ids, err := loadAdmittedNamespaceIds(ctx, db, userId)
	if err != nil {
		return nil, err
	}
	byId, err := loadNamespaceSummaries(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*common_v1.NamespaceSummary, 0, len(ids))
	for _, id := range ids {
		if summary := byId[id]; summary != nil {
			out = append(out, summary)
		}
	}
	return out, nil
}

// loadNamespaceSummaries 批量把 namespace id 解析为展示摘要（IN 一次查询，禁 N+1）。
func loadNamespaceSummaries(ctx context.Context, db *gorm.DB, ids []int64) (map[int64]*common_v1.NamespaceSummary, error) {
	if len(ids) == 0 {
		return map[int64]*common_v1.NamespaceSummary{}, nil
	}
	var namespaces []model.Namespace
	if err := db.WithContext(ctx).
		Select(model.NamespaceFields).
		Where(model.NamespaceColumnId+" IN ?", ids).
		Find(&namespaces).Error; err != nil {
		return nil, err
	}
	result := make(map[int64]*common_v1.NamespaceSummary, len(namespaces))
	for i := range namespaces {
		result[namespaces[i].Id] = namespaceSummaryFromModel(&namespaces[i])
	}
	return result, nil
}

// loadUsersNamespaces 批量按用户加载已绑定的 namespace 摘要（两次 IN 查询，禁 N+1）。
func loadUsersNamespaces(ctx context.Context, db *gorm.DB, users []model.User) (map[int64][]*common_v1.NamespaceSummary, error) {
	result := make(map[int64][]*common_v1.NamespaceSummary, len(users))
	if len(users) == 0 {
		return result, nil
	}
	userIds := make([]int64, 0, len(users))
	for _, u := range users {
		userIds = append(userIds, u.Id)
	}
	var bindings []model.RUserNamespace
	if err := db.WithContext(ctx).
		Where(model.RUserNamespaceColumnUserId+" IN ?", userIds).
		Select(model.RUserNamespaceFields).
		Find(&bindings).Error; err != nil {
		return nil, err
	}
	nsIds := make([]int64, 0, len(bindings))
	seen := make(map[int64]struct{}, len(bindings))
	for _, b := range bindings {
		if b.NamespaceId <= 0 {
			continue
		}
		if _, dup := seen[b.NamespaceId]; dup {
			continue
		}
		seen[b.NamespaceId] = struct{}{}
		nsIds = append(nsIds, b.NamespaceId)
	}
	byId, err := loadNamespaceSummaries(ctx, db, nsIds)
	if err != nil {
		return nil, err
	}
	for _, b := range bindings {
		if summary := byId[b.NamespaceId]; summary != nil {
			result[b.UserId] = append(result[b.UserId], summary)
		}
	}
	return result, nil
}

func namespaceSummaryFromModel(ns *model.Namespace) *common_v1.NamespaceSummary {
	return &common_v1.NamespaceSummary{
		Id:     cast.ToString(ns.Id),
		Code:   ns.Code,
		Type:   ns.Type,
		Name:   ns.Name,
		Status: ns.Status,
	}
}
