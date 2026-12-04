package service

import (
	"context"
	"log/slog"

	iam_v1 "github.com/linjunhao1997/idl/pb/iam"
	"github.com/spf13/cast"
	"google.golang.org/protobuf/types/known/emptypb"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"iam-service/pkg/model"
)

// UpdateAccountNamespaces 设置用户数据命名空间准入（ADR-0010）：
// namespace_ids 全量覆盖（空数组 = 清空）。只写关联表，不触碰 namespace 行或用户行。
// 注意：绑定变更在令牌有效期内不生效（claim 快照，ADR-0010 明确取舍）。
func (service *AccountService) UpdateAccountNamespaces(ctx context.Context, request *iam_v1.UpdateAccountNamespacesRequest) (*emptypb.Empty, error) {
	var user model.User
	err := service.db.WithContext(ctx).
		Select(model.UserFields).
		Where(model.UserColumnId, request.AccountId).
		First(&user).Error
	if err != nil {
		return nil, err
	}
	if err := service.requireAccountScope(ctx, user.Id); err != nil {
		return nil, err
	}

	nsIds := make([]int64, 0, len(request.NamespaceIds))
	seen := make(map[int64]struct{}, len(request.NamespaceIds))
	for _, raw := range request.NamespaceIds {
		id := cast.ToInt64(raw)
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		nsIds = append(nsIds, id)
	}
	if len(nsIds) > 0 {
		var count int64
		err = service.db.WithContext(ctx).Model(model.Namespace{}).
			Where(model.NamespaceColumnId+" IN ?", nsIds).
			Where(model.NamespaceColumnStatus, model.StatusEnabled).
			Count(&count).Error
		if err != nil {
			return nil, err
		}
		if count != int64(len(nsIds)) {
			slog.Warn("update account namespaces rejected: some namespaces not found or disabled",
				"account_id", request.AccountId, "namespace_ids", request.NamespaceIds)
			return nil, ErrNamespaceNotFoundForScope
		}
	}

	err = service.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		del := tx.Where(model.RUserNamespaceColumnUserId+" = ?", user.Id)
		if len(nsIds) > 0 {
			del = del.Where(model.RUserNamespaceColumnNamespaceId+" NOT IN ?", nsIds)
		}
		if err := del.Delete(&model.RUserNamespace{}).Error; err != nil {
			return err
		}
		if len(nsIds) == 0 {
			return nil
		}
		rows := make([]model.RUserNamespace, 0, len(nsIds))
		for _, id := range nsIds {
			rows = append(rows, model.RUserNamespace{UserId: user.Id, NamespaceId: id})
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
	})
	if err != nil {
		slog.Warn("commit account namespace binding failed",
			"account_id", request.AccountId, "namespace_ids", request.NamespaceIds, "error", err)
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
