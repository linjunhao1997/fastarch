package auth

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// ErrNamespaceNotAdmitted 表示请求选择的 namespaceCode 不在令牌数据准入集合内（或解析失败）。
var ErrNamespaceNotAdmitted = status.Error(codes.PermissionDenied, "namespace not admitted")

// NamespaceResolver 把数据归属命名空间 code 解析为 namespace id；仅启用 namespace 有效，
// 停用/不存在返回 error。由宿主注入（DB 查询），拦截器不直接依赖存储。
type NamespaceResolver func(ctx context.Context, code string) (namespaceId int64, err error)

// NamespaceCodeFromMetadata 提取数据归属命名空间选择头 x-fa-namespace-code；缺省返回空串。
func NamespaceCodeFromMetadata(md metadata.MD) string {
	values := md.Get(MetadataNamespaceCode)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// resolveNamespaceCode 把请求头 namespaceCode 解析为数据归属 namespace id，并校验
// ∈ 准入集合。resolver 为空、code 不存在/停用、校验失败一律拒绝（fail-closed）。
// 授权完全来自签名 claim，header 仅是选择信号。
func resolveNamespaceCode(code string, claims *CustomClaims, resolver NamespaceResolver) (int64, error) {
	if resolver == nil || claims == nil {
		return 0, ErrNamespaceNotAdmitted
	}
	nsId, err := resolver(context.Background(), code)
	if err != nil || nsId <= 0 {
		return 0, ErrNamespaceNotAdmitted
	}
	if !IsNamespaceAdmitted(claims, nsId) {
		return 0, ErrNamespaceNotAdmitted
	}
	return nsId, nil
}

// IsNamespaceAdmitted 判断 namespaceId 是否在令牌快照的数据准入集合内。
// admin 旁路（可访问任意命名空间）；其余用户授权完全来自签名 claim。
func IsNamespaceAdmitted(claims *CustomClaims, namespaceId int64) bool {
	if claims == nil || namespaceId <= 0 {
		return false
	}
	if claims.IsAdmin {
		return true
	}
	for _, admitted := range claims.AdmittedNamespaceIds {
		if admitted == namespaceId {
			return true
		}
	}
	return false
}
