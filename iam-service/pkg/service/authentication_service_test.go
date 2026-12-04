package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	iam_v1 "github.com/linjunhao1997/idl/pb/iam"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"gorm.io/gorm"

	"iam-service/pkg/auth"
	"iam-service/pkg/constant"
	"iam-service/pkg/model"
)

// setupProfileTestDB 构造 GetMyProfile 测试库。
func setupProfileTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return setupAccountTestDB(t)
}

// createTestUserWithPassword 创建带 bcrypt 密码摘要的测试用户。
func createTestUserWithPassword(t *testing.T, db *gorm.DB, id int64, username, password, status string) model.User {
	t.Helper()
	user := createTestUser(t, db, id, username, 1)
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	user.PasswordHash = string(hash)
	user.Status = status
	if err := db.Save(&user).Error; err != nil {
		t.Fatalf("save user: %v", err)
	}
	return user
}

func TestGetMyProfile(t *testing.T) {
	db := setupProfileTestDB(t)
	createTestUser(t, db, 1, "one", 1)
	service := NewAuthenticationService(db, nil, nil)

	resp, err := service.GetMyProfile(auth.WithAccountId(context.Background(), 1), &emptypb.Empty{})
	if err != nil {
		t.Fatalf("GetMyProfile() error = %v", err)
	}
	// 个人信息 + 可接入应用列表（统一登录后供控制台数据范围切换使用）
	if resp.Id != "1" || resp.Username != "one" || resp.Email != "" || resp.Nickname != "one" {
		t.Fatalf("GetMyProfile() basic info = %+v", resp)
	}
}

func TestGetMyProfileWithoutSensitiveFields(t *testing.T) {
	db := setupProfileTestDB(t)
	createTestUser(t, db, 1, "one", 1)
	service := NewAuthenticationService(db, nil, nil)

	resp, err := service.GetMyProfile(auth.WithAccountId(context.Background(), 1), &emptypb.Empty{})
	if err != nil {
		t.Fatalf("GetMyProfile() error = %v", err)
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	lower := strings.ToLower(string(raw))
	for _, banned := range []string{"password", "password_hash", "salt", `"ak"`, `"sk"`} {
		if strings.Contains(lower, banned) {
			t.Fatalf("profile response contains sensitive field %q: %s", banned, raw)
		}
	}
}

func TestGetMyProfileUnauthenticated(t *testing.T) {
	db := setupProfileTestDB(t)
	createTestUser(t, db, 1, "one", 1)
	service := NewAuthenticationService(db, nil, nil)

	_, err := service.GetMyProfile(context.Background(), &emptypb.Empty{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("GetMyProfile() without auth error = %v, want Unauthenticated", err)
	}
}

// TestPasswordAuthDisabledAccountRejected 禁用账号即使密码正确也拒绝登录
// （账号状态表单项配套的服务端裁决，宪法 IV：安全决策在服务端）。
func TestPasswordAuthDisabledAccountRejected(t *testing.T) {
	db := setupProfileTestDB(t)
	rdb, _ := setupTestRedis(t)
	createTestUserWithPassword(t, db, 1, "disabled", "password123", constant.AccountStatusDisabled)

	service := NewAuthenticationService(db, rdb, nil)
	ctx := grpc.NewContextWithServerTransportStream(auth.WithAdmin(context.Background()), stubServerTransportStream{})
	_, err := service.PasswordAuth(ctx, &iam_v1.PasswordAuthRequest{
		Identifier: "disabled",
		Password:   "password123",
	})
	if err == nil {
		t.Fatal("expected disabled account login to be rejected")
	}
	// 业务错误码经统一拦截器映射；单测直接断言错误语义
	if !strings.Contains(err.Error(), "账号已禁用") {
		t.Fatalf("expected account disabled error, got %v", err)
	}
}

// stubServerTransportStream 使 PasswordAuth 的 SetHeader 在单测上下文可用。
type stubServerTransportStream struct {
	grpc.ServerTransportStream
}

func (stubServerTransportStream) SetHeader(metadata.MD) error  { return nil }
func (stubServerTransportStream) SendHeader(metadata.MD) error { return nil }
func (stubServerTransportStream) SetTrailer(metadata.MD) error { return nil }

// TestPasswordAuthEnabledAccountAllowed 启用账号正常登录（防误伤）。
// 统一登录（ADR 0008）：令牌只承载身份与接入集合，不携带应用上下文。
func TestPasswordAuthEnabledAccountAllowed(t *testing.T) {
	db := setupProfileTestDB(t)
	rdb, _ := setupTestRedis(t)
	createTestApp(t, db, testAppIdIam, "iam", model.StatusEnabled)
	user := createTestUserWithPassword(t, db, 1, "enabled", "password123", constant.AccountStatusEnabled)
	// 接入集合快照来自显式绑定（删除 home 后不再有隐式准入）
	if err := db.Create(&model.RUserApplication{UserId: user.Id, ApplicationId: testAppIdIam}).Error; err != nil {
		t.Fatalf("bind admitted app: %v", err)
	}

	service := NewAuthenticationService(db, rdb, nil)
	ctx := grpc.NewContextWithServerTransportStream(context.Background(), stubServerTransportStream{})
	resp, err := service.PasswordAuth(ctx, &iam_v1.PasswordAuthRequest{
		Identifier: "enabled",
		Password:   "password123",
	})
	if err != nil {
		t.Fatalf("enabled account login should pass: %v", err)
	}
	if resp.GetAccessToken() == "" {
		t.Fatal("expected non-empty access token")
	}
	token, err := auth.ParseClaims(resp.GetAccessToken())
	if err != nil {
		t.Fatalf("parse issued token: %v", err)
	}
	// 令牌不再携带应用上下文：admittedAppIds 应包含接入应用
	if len(token.AdmittedAppIds) == 0 {
		t.Fatal("issued token should carry admitted app ids")
	}
}

// 密码错误与用户不存在统一语义（不泄露账号存在性），均返回 ErrInvalidAccountPassword。
func TestPasswordAuthInvalidCredentials(t *testing.T) {
	db := setupProfileTestDB(t)
	rdb, _ := setupTestRedis(t)
	createTestUserWithPassword(t, db, 1, "enabled", "password123", constant.AccountStatusEnabled)

	service := NewAuthenticationService(db, rdb, nil)
	ctx := grpc.NewContextWithServerTransportStream(auth.WithAdmin(context.Background()), stubServerTransportStream{})

	// 密码错误
	_, err := service.PasswordAuth(ctx, &iam_v1.PasswordAuthRequest{
		Identifier: "enabled",
		Password:   "wrong-password",
	})
	if err != ErrInvalidAccountPassword {
		t.Fatalf("wrong password error = %v, want %v", err, ErrInvalidAccountPassword)
	}

	// 用户不存在：与密码错误同语义
	_, err = service.PasswordAuth(ctx, &iam_v1.PasswordAuthRequest{
		Identifier: "missing-user",
		Password:   "password123",
	})
	if err != ErrInvalidAccountPassword {
		t.Fatalf("missing user error = %v, want %v", err, ErrInvalidAccountPassword)
	}
}

// TestPasswordAuthIgnoresCallerApplicationCode 调用方自报 application_code 不参与登录：
// 统一登录不接受目标应用参数，令牌只写身份与接入集合（显式绑定）。
func TestPasswordAuthIgnoresCallerApplicationCode(t *testing.T) {
	db := setupProfileTestDB(t)
	rdb, _ := setupTestRedis(t)
	createTestApp(t, db, testAppIdIam, "iam", model.StatusEnabled)
	createTestApp(t, db, testAppIdOrder, "order", model.StatusEnabled)
	user := createTestUserWithPassword(t, db, 1, "iam-user", "password123", constant.AccountStatusEnabled)
	if err := db.Create(&model.RUserApplication{UserId: user.Id, ApplicationId: testAppIdIam}).Error; err != nil {
		t.Fatalf("bind admitted iam app: %v", err)
	}
	// 即使用户也准入 order，自报 code 仍不能改变登录目标
	if err := db.Create(&model.RUserApplication{UserId: user.Id, ApplicationId: testAppIdOrder}).Error; err != nil {
		t.Fatalf("bind user order: %v", err)
	}

	service := NewAuthenticationService(db, rdb, nil)
	baseCtx := grpc.NewContextWithServerTransportStream(context.Background(), stubServerTransportStream{})
	spoofCtx := metadata.NewIncomingContext(baseCtx, metadata.Pairs("application_code", "order"))

	resp, err := service.PasswordAuth(spoofCtx, &iam_v1.PasswordAuthRequest{Identifier: "iam-user", Password: "password123"})
	if err != nil {
		t.Fatalf("PasswordAuth(spoofed code) error = %v", err)
	}
	token, err := auth.ParseClaims(resp.GetAccessToken())
	if err != nil {
		t.Fatalf("parse issued token: %v", err)
	}
	// 自报 code 不改变接入集合：只含显式绑定的 iam 与 order
	if len(token.AdmittedAppIds) != 2 {
		t.Fatalf("admittedAppIds = %v, want explicit bindings", token.AdmittedAppIds)
	}
	seenApps := make(map[int64]bool)
	for _, id := range token.AdmittedAppIds {
		seenApps[id] = true
	}
	if !seenApps[testAppIdIam] || !seenApps[testAppIdOrder] {
		t.Fatalf("admittedAppIds = %v, want bindings (%d) + (%d)", token.AdmittedAppIds, testAppIdIam, testAppIdOrder)
	}

	// ADR-0010：登录门槛看数据命名空间绑定，不再看应用接入（应用仅表达控制台准入）。
	// 无 namespace 绑定的用户一律拒绝登录（fail-closed），自报 code 无法绕过。
	noNsUser := createTestUser(t, db, 2, "no-namespace", 1)
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	noNsUser.PasswordHash = string(hash)
	if err := db.Save(&noNsUser).Error; err != nil {
		t.Fatalf("save user: %v", err)
	}
	// 移除 createTestUser 自动绑定的默认 namespace，模拟无任何数据准入
	if err := db.Where(model.RUserNamespaceColumnUserId, noNsUser.Id).Delete(&model.RUserNamespace{}).Error; err != nil {
		t.Fatalf("remove namespace binding: %v", err)
	}
	_, err = service.PasswordAuth(
		metadata.NewIncomingContext(baseCtx, metadata.Pairs("application_code", "order")),
		&iam_v1.PasswordAuthRequest{Identifier: "no-namespace", Password: "password123"},
	)
	if err == nil {
		t.Fatal("login without any namespace binding should fail")
	}
}

// TestPasswordAuthUnifiedLoginHomeScope 统一登录：只接入业务应用（如 sender/order）的用户
// 无需准入 iam 即可登录；AdmittedAppIds 携带显式绑定的接入集合，令牌不含应用上下文。
// 控制台选择后由前端决定，登录不再锁定任何控制台。
func TestPasswordAuthUnifiedLoginHomeScope(t *testing.T) {
	db := setupProfileTestDB(t)
	rdb, _ := setupTestRedis(t)
	createTestApp(t, db, testAppIdIam, "iam", model.StatusEnabled)
	createTestApp(t, db, testAppIdOrder, "order", model.StatusEnabled)

	user := createTestUserWithPassword(t, db, 20, "order-user", "password123", constant.AccountStatusEnabled)
	if err := db.Create(&model.RUserApplication{UserId: user.Id, ApplicationId: testAppIdOrder}).Error; err != nil {
		t.Fatalf("bind admitted order app: %v", err)
	}
	// 额外显式接入 iam：接入集合应同时包含 order 与 iam。
	if err := db.Create(&model.RUserApplication{UserId: user.Id, ApplicationId: testAppIdIam}).Error; err != nil {
		t.Fatalf("bind user iam: %v", err)
	}

	service := NewAuthenticationService(db, rdb, nil)
	baseCtx := grpc.NewContextWithServerTransportStream(context.Background(), stubServerTransportStream{})
	// 调用方自报 code 与伪造 AK 头都不参与目标应用决策。
	spoofCtx := metadata.NewIncomingContext(baseCtx, metadata.Pairs(
		"application_code", "iam", auth.MetadataAccessKey, "fake-key",
	))
	resp, err := service.PasswordAuth(spoofCtx, &iam_v1.PasswordAuthRequest{Identifier: "order-user", Password: "password123"})
	if err != nil {
		t.Fatalf("unified PasswordAuth error = %v", err)
	}
	token, err := auth.ParseClaims(resp.GetAccessToken())
	if err != nil {
		t.Fatalf("parse issued token: %v", err)
	}
	seen := make(map[int64]bool, len(token.AdmittedAppIds))
	for _, id := range token.AdmittedAppIds {
		seen[id] = true
	}
	if !seen[testAppIdOrder] || !seen[testAppIdIam] {
		t.Fatalf("admittedAppIds = %v, want explicit bindings", token.AdmittedAppIds)
	}
}

// capturingStream 捕获 gRPC SetHeader 写入的 metadata，用于验证 Logout 下发的 Set-Cookie。
type capturingStream struct {
	grpc.ServerTransportStream
	header metadata.MD
}

func (s *capturingStream) SetHeader(md metadata.MD) error {
	if s.header == nil {
		s.header = metadata.MD{}
	}
	for k, v := range md {
		s.header[k] = append(s.header[k], v...)
	}
	return nil
}

func (s *capturingStream) SendHeader(md metadata.MD) error { return s.SetHeader(md) }

func TestLogoutClearsAuthorizationCookie(t *testing.T) {
	stream := &capturingStream{}
	ctx := grpc.NewContextWithServerTransportStream(context.Background(), stream)
	service := NewAuthenticationService(nil, nil, nil)

	if _, err := service.Logout(ctx, &emptypb.Empty{}); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	cookies := stream.header.Get("Set-Cookie")
	if len(cookies) == 0 {
		t.Fatal("Logout() did not set Set-Cookie header")
	}
	joined := strings.Join(cookies, "; ")
	if !strings.Contains(joined, auth.Authorization+"=") {
		t.Errorf("Set-Cookie missing authorization cookie: %s", joined)
	}
	if !strings.Contains(joined, "Max-Age=0") && !strings.Contains(joined, "Max-Age=-1") {
		t.Errorf("Set-Cookie does not expire the cookie: %s", joined)
	}
	if !strings.Contains(joined, "HttpOnly") {
		t.Errorf("Set-Cookie missing HttpOnly: %s", joined)
	}
	if !strings.Contains(joined, "Path=/") {
		t.Errorf("Set-Cookie missing Path=/: %s", joined)
	}
}
