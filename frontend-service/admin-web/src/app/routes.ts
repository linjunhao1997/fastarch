/**
 * 集中管理前端路由路径常量
 * 解决硬编码问题，避免路径分散在多个文件中
 */

// ============ 登录 ============
export const LOGIN_PATH = '/login';
/** 统一登录成功后选择进入哪个控制台（iam / sender / flow / home / cd） */
export const CONSOLE_SELECT_PATH = '/console-select';

// ============ 账号管理 ============
export const ACCOUNT_LIST_PATH = '/account_management/account_list';
export const CREATE_ACCOUNT_PATH = '/account_management/create_account';
export const EDIT_ACCOUNT_PATH = '/account_management/edit_account/:id';

// ============ 应用管理 ============
export const APPLICATION_LIST_PATH = '/application_management/application_list';
export const CREATE_APPLICATION_PATH = '/application_management/create_application';
export const EDIT_APPLICATION_PATH = '/application_management/edit_application/:id';

// ============ 认证管理 ============
// 认证策略（SSO/MFA/OTP）路径常量已随演示 mock 页面一并移除（宪法 XI，2026-12-13）；
// 后端契约落地后再随功能一起恢复。
export const ACCESS_CREDENTIAL_LIST_PATH = '/authentication_management/access_credential_list';

// ============ 授权管理 ============
export const PERMISSION_LIST_PATH = '/authorization_management/permission_list';
export const CREATE_PERMISSION_PATH = '/authorization_management/permission_create';
export const EDIT_PERMISSION_PATH = '/authorization_management/permission_edit/:id';
export const ROLE_MANAGEMENT_PATH = '/authorization_management/role_management';
export const CREATE_ROLE_PATH = '/authorization_management/role_create';
export const EDIT_ROLE_PATH = '/authorization_management/role_edit/:id';
// PERMISSION_SUBSCRIPTION_PATH / RESOURCE_MANAGEMENT_PATH 指向从未注册的路由，
// ROUTE_PATHS / resolvePath 全仓零调用——已作为死代码移除（宪法 XIII YAGNI）。
