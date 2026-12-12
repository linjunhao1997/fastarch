package control

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/linjunhao1997/contrib/pkg/authz"
	"github.com/linjunhao1997/contrib/pkg/dict"
	"github.com/linjunhao1997/contrib/pkg/menu"
	"gorm.io/gorm"
)

// cdServiceSegment 是 cd 应用的服务段（权限码第一段 = 应用 code，GLOSSARY）。
const cdServiceSegment = "cd"

// ErrInvalidPermissionCode 表示菜单展示码格式不合法或不属于 cd 服务段。
var ErrInvalidPermissionCode = errors.New("权限码不合法：必须是 cd.<域>.<动作>")

var permissionCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){2,}$`)

// fixedApplicationId 供菜单/字典钩子使用：cd 的应用 id 固定，不取 token 里的
// applicationId（那是 IAM 多应用控制台的运行时切换语义，ADR 0005）。
func fixedApplicationId(appId int64) func(context.Context) (int64, error) {
	return func(context.Context) (int64, error) { return appId, nil }
}

// validateCdPermissionCode 校验菜单展示码：格式合法且服务段属于 cd。
func validateCdPermissionCode(_ context.Context, _ int64, code string) error {
	if !permissionCodePattern.MatchString(code) {
		return ErrInvalidPermissionCode
	}
	segment := strings.SplitN(code, ".", 2)[0]
	if segment != cdServiceSegment {
		return ErrInvalidPermissionCode
	}
	return nil
}

// NewMenuService 构建 contrib 菜单能力（ADR 0001，cd 自持表），注入 cd 宿主钩子。
func NewMenuService(db *gorm.DB, applicationID int64) (*menu.MenuService, error) {
	return menu.NewMenuService(menu.Config{
		DB:                       db,
		ApplicationIdFromContext: fixedApplicationId(applicationID),
		AccountIdFromContext:     authz.GetAccountId,
		ValidatePermissionCode:   validateCdPermissionCode,
	})
}

// NewDictService 构建 contrib 字典能力（cd 自持表），注入 cd 宿主钩子。
func NewDictService(db *gorm.DB, applicationID int64) (*dict.DictService, error) {
	return dict.NewDictService(dict.Config{
		DB:                       db,
		ApplicationIdFromContext: fixedApplicationId(applicationID),
		AccountIdFromContext:     authz.GetAccountId,
	})
}
