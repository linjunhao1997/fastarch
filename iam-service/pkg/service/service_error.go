package service

import (
	"errors"

	"github.com/linjunhao1997/contrib/pkg/dict"
	"github.com/linjunhao1997/contrib/pkg/menu"
	"google.golang.org/grpc/codes"
)

// Error 是业务错误：Code 为业务错误码，通过 grpclib ErrorInterceptor 转成
// gRPC ErrorInfo 的 reason 透传给客户端；grpcCode 决定对应的 gRPC/HTTP 状态码。
type Error struct {
	Code     string
	grpcCode codes.Code
	Err      error
}

func (e *Error) Error() string {
	return e.Err.Error()
}

func (e *Error) Unwrap() error {
	return e.Err
}

// BusinessCode 实现 grpclib.BusinessError，业务码随 ErrorInfo.Reason 下发。
func (e *Error) BusinessCode() string {
	return e.Code
}

// GRPCCode 实现 grpclib 的可选接口；未指定时默认 InvalidArgument。
func (e *Error) GRPCCode() codes.Code {
	if e.grpcCode == 0 {
		return codes.InvalidArgument
	}
	return e.grpcCode
}

// NewError 创建业务错误，gRPC 状态码默认 InvalidArgument。
func NewError(code string, err error) *Error {
	return &Error{Code: code, Err: err}
}

// NewErrorWithCode 创建业务错误并显式指定 gRPC 状态码。
func NewErrorWithCode(code string, grpcCode codes.Code, err error) *Error {
	return &Error{Code: code, grpcCode: grpcCode, Err: err}
}

var (
	ErrInvalidAccountPassword   = NewErrorWithCode("1001001", codes.Unauthenticated, errors.New("invalid account password"))
	ErrUpdateAccountBusy        = NewErrorWithCode("1001002", codes.FailedPrecondition, errors.New("用户已被他人修改，请刷新后重试"))
	ErrRoleCodeDuplicated       = NewErrorWithCode("1001005", codes.AlreadyExists, errors.New("角色编码已被占用"))
	ErrPermissionCodeDuplicated = NewErrorWithCode("1001006", codes.AlreadyExists, errors.New("权限编码已被占用"))
	ErrAccountReferenced        = NewErrorWithCode("1001007", codes.FailedPrecondition, errors.New("用户已被绑定角色，请先解除绑定"))
	ErrAccountDisabled          = NewErrorWithCode("1001008", codes.PermissionDenied, errors.New("账号已禁用"))
	ErrRoleReferenced           = NewErrorWithCode("1001008", codes.FailedPrecondition, errors.New("角色已被用户绑定，请先解除绑定"))
	ErrPermissionReferenced     = NewErrorWithCode("1001009", codes.FailedPrecondition, errors.New("权限已被角色引用，请先解除引用"))
	ErrRoleNotFound             = NewErrorWithCode("1001010", codes.InvalidArgument, errors.New("角色编码不存在"))
	ErrPermissionNotFound       = NewErrorWithCode("1001011", codes.InvalidArgument, errors.New("权限编码不存在"))
	ErrUpdateRoleBusy           = NewErrorWithCode("1001012", codes.FailedPrecondition, errors.New("角色已被他人修改，请刷新后重试"))
	ErrUpdatePermissionBusy     = NewErrorWithCode("1001013", codes.FailedPrecondition, errors.New("权限已被他人修改，请刷新后重试"))
	ErrInvalidPermissionCode    = NewErrorWithCode("1001014", codes.InvalidArgument, errors.New("权限码格式不合法，须为 服务.模块.操作（如 iam.user.delete）"))
	ErrRoleAdminProtected       = NewErrorWithCode("1001018", codes.FailedPrecondition, errors.New("管理员角色为系统内置，禁止删除"))
	ErrRoleAdminUpdateProtected = NewErrorWithCode("1001019", codes.FailedPrecondition, errors.New("管理员角色为系统内置，禁止修改"))
	ErrApplicationInvalid       = NewErrorWithCode("1001020", codes.InvalidArgument, errors.New("应用不存在或未启用"))
	ErrUsernameDuplicated       = NewErrorWithCode("1001027", codes.AlreadyExists, errors.New("用户名已被占用"))
	ErrUsernameRequired         = NewErrorWithCode("1001046", codes.InvalidArgument, errors.New("用户名不能为空"))
	ErrEmailDuplicated          = NewErrorWithCode("1001048", codes.AlreadyExists, errors.New("邮箱已被占用"))
	ErrPasswordRequired         = NewErrorWithCode("1001049", codes.InvalidArgument, errors.New("初始密码不能为空"))
	// specs/009-ak-sk-auth 访问凭证域（1001040 起）
	ErrAccessCredentialNotFound       = NewErrorWithCode("1001040", codes.NotFound, errors.New("访问凭证不存在"))
	ErrAccessCredentialAccountInvalid = NewErrorWithCode("1001041", codes.FailedPrecondition, errors.New("绑定用户不存在或已停用"))
	ErrAccessCredentialLimitExceeded  = NewErrorWithCode("1001042", codes.ResourceExhausted, errors.New("该用户凭证数量已达上限"))
	ErrAccessCredentialSkDecrypt      = NewErrorWithCode("1001043", codes.Internal, errors.New("凭证密钥解密失败，请检查加密密钥配置"))
	ErrAccessCredentialUpdateBusy     = NewErrorWithCode("1001044", codes.FailedPrecondition, errors.New("凭证已被他人修改，请刷新后重试"))
	ErrAccountReferencedByCredential  = NewErrorWithCode("1001045", codes.FailedPrecondition, errors.New("用户名下存在访问凭证，请先删除凭证"))
	ErrAccessCredentialStatusInvalid  = NewErrorWithCode("1001047", codes.InvalidArgument, errors.New("凭证状态不合法：仅支持 enabled/disabled"))
	// 菜单/字典错误已随通用能力抽至 contrib（ADR 0001）；
	// 此处保留别名以维持既有引用与业务码
	ErrMenuNotFound           = menu.ErrMenuNotFound
	ErrMenuHasChildren        = menu.ErrMenuHasChildren
	ErrUpdateMenuBusy         = menu.ErrUpdateMenuBusy
	ErrDictTypeCodeDuplicated = dict.ErrDictTypeCodeDuplicated
	ErrDictTypeReferenced     = dict.ErrDictTypeReferenced
	ErrUpdateDictTypeBusy     = dict.ErrUpdateDictTypeBusy
	ErrUpdateDictItemBusy     = dict.ErrUpdateDictItemBusy
	// 多应用域（#8 裁决：应用上下文由 token 承载，数据按应用隔离）
	ErrApplicationContextRequired    = NewErrorWithCode("1001057", codes.FailedPrecondition, errors.New("请先选择应用"))
	ErrPermissionCodeSegmentMismatch = NewErrorWithCode("1001058", codes.InvalidArgument, errors.New("权限码服务段与当前应用不一致"))
	ErrApplicationNotFoundForScope   = NewErrorWithCode("1001059", codes.NotFound, errors.New("应用不存在"))
	ErrApplicationCodeDuplicated     = NewErrorWithCode("1001060", codes.AlreadyExists, errors.New("应用服务段编码已被占用"))
	// 数据边界（ADR 0008）：非 admin 未注入数据范围应用 / 只能操作本范围的数据
	ErrDataScopeRequired = NewErrorWithCode("1001061", codes.InvalidArgument, errors.New("数据范围应用未指定"))
	ErrAccountOutOfScope = NewErrorWithCode("1001062", codes.PermissionDenied, errors.New("只能查看/操作本数据范围的用户"))
	// 登录锁定应用（ADR 0007）：非 admin 未获得目标应用准入时拒绝登录
	ErrApplicationAccessDenied = NewErrorWithCode("1001063", codes.PermissionDenied, errors.New("无权进入该应用"))
	// 角色归属应用（推翻 ADR 0006 的「角色全局」）：非 admin 仅可见/可操作所属应用的角色
	ErrRoleOutOfScope = NewErrorWithCode("1001064", codes.PermissionDenied, errors.New("只能查看/操作所属应用的角色"))
	// 权限归属应用（ADR 0006 数据边界扩展到权限管理）：非 admin 仅可见/可操作所属应用的权限码
	ErrPermissionOutOfScope = NewErrorWithCode("1001065", codes.PermissionDenied, errors.New("只能查看/操作所属应用的权限码"))
	// 应用域写操作硬门槛（ADR 0006 补充）：创建/修改/删除仅限 admin 或系统调用
	ErrApplicationAdminRequired = NewErrorWithCode("1001066", codes.PermissionDenied, errors.New("应用管理仅限管理员操作"))
	// 应用删除引用校验（ADR 0006 补充）：角色/权限/菜单/字典归属与用户 home/准入均引用应用
	ErrApplicationReferenced = NewErrorWithCode("1001067", codes.FailedPrecondition, errors.New("应用已被数据引用，请先解除引用"))
	// 内置 admin 角色绑定保护（ADR 0006 补充）：非 admin 禁绑，防经角色绑定提权
	ErrRoleAdminBindForbidden = NewErrorWithCode("1001068", codes.PermissionDenied, errors.New("内置管理员角色仅限管理员绑定"))
	// 凭证归属应用越界：归属应用不在绑定用户的接入集合内（或不存在/停用）
	ErrCredentialAppNotAdmitted = NewErrorWithCode("1001069", codes.PermissionDenied, errors.New("凭证归属应用不在该用户的接入范围内"))
	// AK/SK 凭证认证失败：AK 不存在 / 凭证停用或过期 / SK 不匹配，统一语义不泄露账号存在性
	ErrCredentialAuthFailed = NewErrorWithCode("1001070", codes.Unauthenticated, errors.New("凭证无效或已过期"))
	// 数据命名空间域（ADR-0010）
	ErrNamespaceNotFoundForScope = NewErrorWithCode("1001071", codes.NotFound, errors.New("数据命名空间不存在或未启用"))
	ErrNamespaceNotFound         = NewErrorWithCode("1001072", codes.NotFound, errors.New("数据命名空间不存在"))
	ErrNamespaceCodeDuplicated   = NewErrorWithCode("1001073", codes.AlreadyExists, errors.New("数据命名空间编码已被占用"))
	ErrNamespaceReferenced       = NewErrorWithCode("1001074", codes.FailedPrecondition, errors.New("数据命名空间已被用户绑定或业务数据引用，请先解除"))
	ErrNamespaceAdminRequired    = NewErrorWithCode("1001075", codes.PermissionDenied, errors.New("数据命名空间管理仅限管理员操作"))
	ErrNamespaceUpdateBusy       = NewErrorWithCode("1001076", codes.FailedPrecondition, errors.New("数据命名空间已被他人修改，请刷新后重试"))
	ErrNamespaceAccessDenied     = NewErrorWithCode("1001077", codes.PermissionDenied, errors.New("无权访问任何数据命名空间"))
)
