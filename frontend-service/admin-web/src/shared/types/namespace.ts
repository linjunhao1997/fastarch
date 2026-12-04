/**
 * 数据命名空间（t_namespace，ADR-0010）的跨应用视图。
 * namespace 是唯一的数据隔离维度；application 仅作为功能配置（角色归属/菜单）维度。
 * code 为服务段数据隔离键，创建后不可改。
 */

/** 数据命名空间（NamespaceService.ListNamespaces 返回的完整视图） */
export interface Namespace {
  id: string;
  code: string;
  /** organization / project / customer，纯分类标签，隔离规则一致 */
  type: string;
  name: string;
  /** enabled 启用 / disabled 禁用 */
  status: string;
  version: number;
  createdBy: string;
  updatedBy: string;
  createTime: string;
  updateTime: string;
}

/** 当前登录用户可访问的数据命名空间摘要（GetMyProfile.namespaces） */
export interface MyProfileNamespace {
  id: string;
  code: string;
  type: string;
  name: string;
  status: string;
}
