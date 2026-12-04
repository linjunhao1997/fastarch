package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"iam-service/pkg/auth"
	"iam-service/pkg/cipher"
	"iam-service/pkg/constant"
	"iam-service/pkg/model"

	"github.com/go-dev-frame/sponge/pkg/krand"
	iam_v1 "github.com/linjunhao1997/idl/pb/iam"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/cast"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"
)

type AuthenticationService struct {
	db  *gorm.DB
	rdb *redis.Client
	aes *cipher.AESGCM
}

var _ iam_v1.AuthenticationServiceServer = (*AuthenticationService)(nil)

// jwtDuration 是 access token 的有效期；PasswordAuth 与 CredentialAuth 共用。
const jwtDuration = 30 * time.Minute

// NewAuthenticationService 构造统一登录认证服务。aes 供 AK/SK 凭证认证解密 SK 使用。
func NewAuthenticationService(db *gorm.DB, rdb *redis.Client, aes *cipher.AESGCM) iam_v1.AuthenticationServiceServer {
	return &AuthenticationService{db: db, rdb: rdb, aes: aes}
}

// PasswordAuth 密码登录（011 模型：t_user + bcrypt 摘要）。
// identifier 为双标识（username 或 email）：单次 OR 条件查询命中其一即取用户，
// 命中后 bcrypt 校验；用户不存在与密码错误统一语义，不泄露账号存在性。
func (a AuthenticationService) PasswordAuth(ctx context.Context, request *iam_v1.PasswordAuthRequest) (*iam_v1.PasswordAuthResponse, error) {
	var user model.User
	err := a.db.WithContext(ctx).
		Select(model.UserFields).
		Where(model.UserColumnUsername+" = ? OR "+model.UserColumnEmail+" = ?", request.Identifier, request.Identifier).
		First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 用户不存在与密码错误统一语义，不泄露账号存在性
			return nil, ErrInvalidAccountPassword
		}
		slog.Warn("query user for login failed", "identifier", request.Identifier, "error", err)
		return nil, err
	}

	// bcrypt 校验：password_hash 直接与明文比对，无盐字段
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(request.Password)); err != nil {
		return nil, ErrInvalidAccountPassword
	}
	// 禁用账号拒绝登录（服务端安全裁决，fail-closed）
	if user.Status == constant.AccountStatusDisabled {
		return nil, ErrAccountDisabled
	}

	// 权限并集计算与读穿回源共用同一实现（research.md D6-①）
	jwtStr, expiresIn, err := a.issueAccessToken(ctx, user)
	if err != nil {
		return nil, err
	}

	expirationTime := time.Now().Add(time.Duration(expiresIn) * time.Second)
	accessTokenCookie := http.Cookie{
		Name:     auth.Authorization,
		Value:    jwtStr,
		Expires:  expirationTime,
		Path:     "/",
		HttpOnly: true,
	}
	err = grpc.SetHeader(ctx, metadata.Pairs("Set-Cookie", accessTokenCookie.String()))
	if err != nil {
		return nil, err
	}
	return &iam_v1.PasswordAuthResponse{
		AccessToken: jwtStr,
	}, nil
}

// issueAccessToken 计算权限快照、校验接入集合并签发 access token（两条认证路径共用）。
// 令牌只承载身份与接入集合，不携带应用上下文（ADR 0007/0008）。
func (a AuthenticationService) issueAccessToken(ctx context.Context, user model.User) (string, int64, error) {
	if err := loadUserPermissionGraph(ctx, a.db, &user); err != nil {
		return "", 0, err
	}
	isAdmin := false
	for _, role := range user.RoleList {
		// 超管判定按标志（000014 起）：角色码应用内唯一，各应用可自建 'admin'
		// 应用级角色，按码判定会把应用级管理员误升为平台超管。
		if role.IsSuperAdmin {
			isAdmin = true
			break
		}
	}
	keys := collectUserPermissionCodes(user)
	jsonData, err := json.Marshal(keys)
	if err != nil {
		return "", 0, err
	}
	if err = a.rdb.Set(ctx, constant.GetAccountPermissionKey(user.Id), jsonData, constant.AccountPermissionSnapshotTTL).Err(); err != nil {
		return "", 0, err
	}

	// 控制台准入快照（ADR-0010 后仅表达可进入哪些应用，不再承担数据隔离）。
	admittedAppIds, err := loadAdmittedAppIds(ctx, a.db, user.Id)
	if err != nil {
		slog.Warn("load admitted apps for jwt failed", "account_id", user.Id, "error", err)
		return "", 0, err
	}
	// 数据准入快照写入 JWT：运行时 namespace 数据范围校验以此为准（授权来自签名，
	// header namespaceCode 仅是选择信号）。集合 = t_r_user_namespace 显式绑定。
	admittedNamespaceIds, err := loadAdmittedNamespaceIds(ctx, a.db, user.Id)
	if err != nil {
		slog.Warn("load admitted namespaces for jwt failed", "account_id", user.Id, "error", err)
		return "", 0, err
	}
	// ADR-0010：非 admin 必须至少绑定一个数据命名空间才能登录（无数据可见则无意义）。
	// 此处是唯一的登录期 fail-closed 门槛（admin 旁路）。
	if !isAdmin && len(admittedNamespaceIds) == 0 {
		return "", 0, ErrNamespaceAccessDenied
	}
	jwtStr, err := auth.GenerateJWT(auth.ClaimsParam{
		UserId:               cast.ToString(user.Id),
		Username:             user.Username,
		ExpirationTime:       time.Now().Add(jwtDuration),
		IsAdmin:              isAdmin,
		Jti:                  cast.ToString(krand.NewID()),
		AdmittedAppIds:       admittedAppIds,
		AdmittedNamespaceIds: admittedNamespaceIds,
	})
	if err != nil {
		return "", 0, err
	}
	return jwtStr, int64(jwtDuration.Seconds()), nil
}

// CredentialAuth 用个人 AK/SK 换取短期 access token（机机入口）。
// 校验顺序与失败语义：AK 不存在 / 凭证停用 / 已过期 / SK 不匹配一律统一的未认证错误，
// 不泄露"AK 是否存在"；凭证只证明身份，签发出的 token 仍按绑定用户的 RBAC 判权。
func (a AuthenticationService) CredentialAuth(ctx context.Context, request *iam_v1.CredentialAuthRequest) (*iam_v1.CredentialAuthResponse, error) {
	var credential model.AccessCredential
	err := a.db.WithContext(ctx).
		Select(model.AccessCredentialFields).
		Where(model.AccessCredentialColumnAccessKey, strings.TrimSpace(request.AccessKey)).
		First(&credential).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCredentialAuthFailed
		}
		slog.Warn("query access credential for auth failed", "error", err)
		return nil, err
	}
	if credential.Status != constant.AccessCredentialStatusEnabled {
		return nil, ErrCredentialAuthFailed
	}
	if credential.ExpireTime != nil && credential.ExpireTime.Before(time.Now()) {
		return nil, ErrCredentialAuthFailed
	}
	if a.aes == nil {
		return nil, ErrAccessCredentialSkDecrypt
	}
	secret, err := a.aes.Decrypt(credential.SecretKeyCipher)
	if err != nil {
		slog.Error("decrypt credential secret failed", "access_key", credential.AccessKey, "error", err)
		return nil, ErrAccessCredentialSkDecrypt
	}
	// 常数时间比较，避免按字节差异探测 SK
	if subtle.ConstantTimeCompare(secret, []byte(request.SecretKey)) != 1 {
		return nil, ErrCredentialAuthFailed
	}

	var user model.User
	err = a.db.WithContext(ctx).
		Select(model.UserFields).
		Where(model.UserColumnId, credential.UserId).
		First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCredentialAuthFailed
		}
		slog.Warn("query credential bound user failed", "account_id", credential.UserId, "error", err)
		return nil, err
	}
	if user.Status == constant.AccountStatusDisabled {
		return nil, ErrAccountDisabled
	}

	token, expiresIn, err := a.issueAccessToken(ctx, user)
	if err != nil {
		return nil, err
	}
	return &iam_v1.CredentialAuthResponse{
		AccessToken: token,
		ExpiresIn:   expiresIn,
		UserId:      cast.ToString(user.Id),
	}, nil
}

// GetMyProfile 返回当前登录用户的个人信息（username/nickname/email/status/审计）。
// 仅凭登录态（JWT accountId）获取，不接收用户标识参数；响应不含密码摘要等敏感字段。
func (a AuthenticationService) GetMyProfile(ctx context.Context, empty *emptypb.Empty) (*iam_v1.GetMyProfileResponse, error) {
	accountId := auth.GetAccountId(ctx)
	if accountId == 0 {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	var user model.User
	err := a.db.WithContext(ctx).
		Select(model.UserFields).
		Where(model.UserColumnId, accountId).
		First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// token 对应的账号已不存在：按未认证处理，不泄露账号存在性
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		slog.Warn("get my profile failed", "account_id", accountId, "error", err)
		return nil, err
	}
	isAdmin := auth.IsAdminFromContext(ctx)
	admittedApps, err := loadAdmittedApplicationSummaries(ctx, a.db, user.Id, isAdmin)
	if err != nil {
		slog.Warn("load admitted applications for profile failed", "account_id", accountId, "error", err)
		return nil, err
	}
	admittedNamespaces, err := loadAdmittedNamespaceSummaries(ctx, a.db, user.Id, isAdmin)
	if err != nil {
		slog.Warn("load admitted namespaces for profile failed", "account_id", accountId, "error", err)
		return nil, err
	}
	return &iam_v1.GetMyProfileResponse{
		Id:           cast.ToString(user.Id),
		Username:     user.Username,
		Nickname:     user.Nickname,
		Email:        user.EmailString(),
		Status:       user.Status,
		CreatedBy:    user.CreatedBy,
		CreateTime:   timestamppb.New(user.CreateTime),
		IsAdmin:      isAdmin,
		Applications: admittedApps,
		Namespaces:   admittedNamespaces,
	}, nil
}

// Logout 清除登录态 HttpOnly Cookie。
// 需要登录态（见 auth.authOnlyMethods），前端据此同步清除 localStorage token。
// Cookie 的 Name/Path 必须与 PasswordAuth 下发保持一致，否则浏览器不会删除。
func (a AuthenticationService) Logout(ctx context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	expired := http.Cookie{
		Name:     auth.Authorization,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	if err := grpc.SetHeader(ctx, metadata.Pairs("Set-Cookie", expired.String())); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
