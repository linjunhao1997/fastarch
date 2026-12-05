-- 000023 cd-service 第五宿主接入（ADR 0001/0003/0005/0008）：cd 应用注册 + cd.* 权限码 + cd_admin 角色与 dev 接入种子。
-- 菜单/字典数据归 cd 自持库（不在 IAM）；IAM 只登记应用、权限码与角色。
-- 幂等：INSERT ... WHERE NOT EXISTS。

-- 1) cd 应用（固定 id=5 供 cd 库跨库弱引用 application_id；
--    secret_hash 为 dev secret 明文 'cd-dev-secret-please-change-in-prod' 的 sha256 hex，
--    生产经应用管理页重置密钥，dev 明文不入仓）。
INSERT INTO t_application (id, app_id, code, name, secret_hash, status, version, created_by, updated_by, create_time, update_time)
SELECT 5, '5', 'cd', '持续交付平台', '87bbdcb80a84f9f9987cfae049b0206e930ffe9bd462b602a364b32c459e26a4', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_application WHERE code = 'cd');

INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.list', '容器列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.get', '容器详情', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.start', '容器启动', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.start');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.stop', '容器停止', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.stop');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.restart', '容器重启', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.restart');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.remove', '容器删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.remove');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.logs', '容器日志', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.logs');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.container.exec', '容器内执行命令', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.container.exec');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.image.list', '镜像列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.image.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.image.remove', '镜像删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.image.remove');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.image.build', '镜像构建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.image.build');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.cluster.list', '集群列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.cluster.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.cluster.summary', '集群概览', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.cluster.summary');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.namespace.list', '命名空间列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.namespace.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.node.list', '节点列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.node.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.workload.list', '工作负载列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.workload.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.workload.create', '工作负载创建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.workload.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.workload.scale', '工作负载扩缩容', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.workload.scale');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.workload.restart', '工作负载重启', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.workload.restart');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.workload.delete', '工作负载删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.workload.delete');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.pod.list', 'Pod 列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.pod.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.pod.delete', 'Pod 删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.pod.delete');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.pod.logs', 'Pod 日志', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.pod.logs');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.pod.exec', 'Pod 内执行命令', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.pod.exec');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.event.list', '事件列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.event.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.menu.create', '菜单创建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.menu.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.menu.get', '菜单查询', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.menu.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.menu.list', '菜单列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.menu.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.menu.update', '菜单更新', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.menu.update');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.menu.delete', '菜单删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.menu.delete');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.dict.create', '字典创建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.dict.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.dict.get', '字典查询', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.dict.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.dict.list', '字典列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.dict.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.dict.update', '字典更新', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.dict.update');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.dict.delete', '字典删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.dict.delete');

-- 角色 cd_admin：绑定全部 cd.* 权限码
INSERT INTO t_role (id, code, name, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 5000000000000000002, 'cd_admin', '持续交付平台管理员', '持续交付平台控制台管理员（dev 种子）', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), 5
WHERE NOT EXISTS (SELECT 1 FROM t_role WHERE code = 'cd_admin');

INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code LIKE 'cd.%'
WHERE r.code = 'cd_admin'
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );

-- dev 种子：当前用户接入 cd 应用并授予 cd_admin（生产环境改由管理员分配）
INSERT INTO t_r_user_application (user_id, application_id)
SELECT u.id, a.id
FROM t_user u
JOIN t_application a ON a.code = 'cd'
WHERE u.username = 'linjunhao'
  AND NOT EXISTS (
    SELECT 1 FROM t_r_user_application x WHERE x.user_id = u.id AND x.application_id = a.id
  );

INSERT INTO t_r_user_role (user_id, role_id)
SELECT u.id, r.id
FROM t_user u
JOIN t_role r ON r.code = 'cd_admin'
WHERE u.username = 'linjunhao'
  AND NOT EXISTS (
    SELECT 1 FROM t_r_user_role x WHERE x.user_id = u.id AND x.role_id = r.id
  );
