package model

// RUserNamespace 用户-数据命名空间绑定（t_r_user_namespace，ADR-0010）：
// 表达用户可访问哪些命名空间的数据。多对多，(user_id, namespace_id) 唯一。
type RUserNamespace struct {
	Id          int64 `gorm:"column:id;primaryKey"`
	UserId      int64 `gorm:"column:user_id;index"`
	NamespaceId int64 `gorm:"column:namespace_id"`
}

func (r *RUserNamespace) TableName() string { return "t_r_user_namespace" }

const (
	RUserNamespaceColumnId          = "id"
	RUserNamespaceColumnUserId      = "user_id"
	RUserNamespaceColumnNamespaceId = "namespace_id"
)

var RUserNamespaceFields = []string{
	RUserNamespaceColumnId, RUserNamespaceColumnUserId, RUserNamespaceColumnNamespaceId,
}
