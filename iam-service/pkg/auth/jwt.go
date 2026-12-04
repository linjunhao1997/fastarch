package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// JWTSecretEnv 是 JWT 签名密钥的环境变量名。IAM 签发、CD 校验必须注入同一个值。
	JWTSecretEnv = "FA_JWT_SECRET"
	// minJWTSecretLength 是签名密钥的最小字节数（HS256 至少 32 字节）。
	minJWTSecretLength = 32
)

// devJWTSecret 是本地开发/未做安全加固环境的回退密钥。
// 生产环境（app.mode=release）禁止使用：ConfigureJWTSecret 会 fail-fast。
// 每次进程启动随机生成，杜绝任何可预测的固定弱密钥入库。
var devJWTSecret = randomDevSecret()

func randomDevSecret() []byte {
	b := make([]byte, minJWTSecretLength)
	if _, err := rand.Read(b); err != nil {
		panic("generate dev jwt secret: " + err.Error())
	}
	return []byte(hex.EncodeToString(b))
}

// jwtSecret 可通过 ConfigureJWTSecret 在启动时覆盖；测试中保持进程内一致即可。
var jwtSecret = loadJWTSecret()

func loadJWTSecret() []byte {
	if s := strings.TrimSpace(os.Getenv(JWTSecretEnv)); s != "" {
		if len(s) < minJWTSecretLength {
			// 弱密钥直接终止，避免以可预测密钥运行。
			panic(fmt.Sprintf("%s must be at least %d bytes", JWTSecretEnv, minJWTSecretLength))
		}
		return []byte(s)
	}
	return devJWTSecret
}

// ConfigureJWTSecret 在启动阶段校验并注入签名密钥。
// production=true 时未显式注入密钥直接返回错误，禁止以回退密钥运行。
func ConfigureJWTSecret(secret string, production bool) error {
	s := strings.TrimSpace(secret)
	if s == "" {
		if production {
			return fmt.Errorf("JWT secret is required in production: set %s environment variable (min %d bytes)", JWTSecretEnv, minJWTSecretLength)
		}
		return nil
	}
	if len(s) < minJWTSecretLength {
		return fmt.Errorf("%s must be at least %d bytes, got %d", JWTSecretEnv, minJWTSecretLength, len(s))
	}
	jwtSecret = []byte(s)
	return nil
}

type CustomClaims struct {
	UserId   string `json:"userId"`
	Username string `json:"username"`
	Roles    string `json:"roles"`
	IsAdmin  bool   `json:"isAdmin"`
	// AdmittedAppIds 为签发时快照的用户控制台准入应用集合（t_r_user_application，ADR-0010 后
	// 不再承担数据隔离）。保留以兼容既有调用方。
	AdmittedAppIds []int64 `json:"admittedAppIds"`
	// AdmittedNamespaceIds 为签发时快照的用户数据命名空间集合（t_r_user_namespace，ADR-0010）。
	// 运行时校验 x-fa-namespace-code 是否为其中之一：授权来自签名 claim，header 仅为选择信号。
	AdmittedNamespaceIds []int64 `json:"admittedNamespaceIds"`
	jwt.RegisteredClaims
}

type ClaimsParam struct {
	UserId         string    `json:"userId"`
	Username       string    `json:"username"`
	ExpirationTime time.Time `json:"expirationTime"`
	IsAdmin        bool      `json:"isAdmin"`
	// Jti 令牌唯一标识：作为服务端 app 上下文映射（app:ctx:{jti}）的键。
	Jti string `json:"jti"`
	// AdmittedAppIds 用户可进入的控制台应用集合（ADR-0010 后不用于数据隔离）。
	AdmittedAppIds []int64 `json:"admittedAppIds"`
	// AdmittedNamespaceIds 用户可切换的数据归属命名空间集合；admin 可为空（旁路校验）。
	AdmittedNamespaceIds []int64 `json:"admittedNamespaceIds"`
}

func GenerateJWT(param ClaimsParam) (string, error) {
	if param.ExpirationTime.IsZero() {
		return "", errors.New("jwt expiration time is required")
	}
	admitted := make([]int64, len(param.AdmittedAppIds))
	copy(admitted, param.AdmittedAppIds)
	admittedNs := make([]int64, len(param.AdmittedNamespaceIds))
	copy(admittedNs, param.AdmittedNamespaceIds)
	claims := &CustomClaims{
		UserId:               param.UserId,
		Username:             param.Username,
		IsAdmin:              param.IsAdmin,
		AdmittedAppIds:       admitted,
		AdmittedNamespaceIds: admittedNs,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        param.Jti,
			ExpiresAt: jwt.NewNumericDate(param.ExpirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString(jwtSecret)
	if err != nil {
		return "", err
	}

	return tokenString, nil
}

// ParseClaims 单次解析并校验令牌，返回完整 claims。拦截器据此一次取全
// accountId/isAdmin/jti/admittedAppIds，避免多次解析。
// 强制要求 exp 声明且仅接受 HS256，杜绝无过期令牌与算法混淆。
func ParseClaims(tokenString string) (*CustomClaims, error) {
	if len(tokenString) == 0 {
		return nil, errors.New("invalid token")
	}
	token, err := jwt.ParseWithClaims(tokenString, &CustomClaims{}, func(token *jwt.Token) (interface{}, error) {
		return jwtSecret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if claims, ok := token.Claims.(*CustomClaims); ok && token.Valid {
		return claims, nil
	}
	return nil, errors.New("invalid token")
}

// GetAccountIdFromJwt 解析令牌返回用户 id（兼容既有调用方）。
func GetAccountIdFromJwt(tokenString string) (string, error) {
	claims, err := ParseClaims(tokenString)
	if err != nil {
		return "", err
	}
	return claims.UserId, nil
}

// IsAdminFromJwt 解析令牌返回是否管理员（兼容既有调用方）。
func IsAdminFromJwt(tokenString string) (bool, error) {
	claims, err := ParseClaims(tokenString)
	if err != nil {
		return false, err
	}
	return claims.IsAdmin, nil
}
