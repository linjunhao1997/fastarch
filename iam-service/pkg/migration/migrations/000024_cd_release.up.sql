-- 000024 cd 发布链路权限码：原 8084 发布控制台迁移到 /cd 控制台后新增的
-- 流水线/运行/审批/回滚/Webhook 审计权限，并绑定到 cd_admin 角色。
-- 幂等：INSERT ... WHERE NOT EXISTS。

INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.release.list', '发布列表', 'api', '流水线/环境/运行记录/发布总览', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.release.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.release.get', '发布详情', 'api', '发布运行详情与日志', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.release.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.release.create', '发起发布', 'api', '按流水线与环境发起一次发布', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.release.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.release.approve', '审批发布', 'api', '通过待审批的发布', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.release.approve');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.release.reject', '拒绝发布', 'api', '拒绝待审批的发布', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.release.reject');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.release.rollback', '回滚环境', 'api', '把环境回滚到上一版本', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.release.rollback');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'cd.webhook.list', 'Webhook 审计', 'api', 'Git Webhook 触发审计记录', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'cd')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'cd.webhook.list');

INSERT INTO t_r_role_permission (role_id, permission_id)
SELECT r.id, p.id
FROM t_role r
JOIN t_permission p ON p.code IN ('cd.release.list', 'cd.release.get', 'cd.release.create',
  'cd.release.approve', 'cd.release.reject', 'cd.release.rollback', 'cd.webhook.list')
WHERE r.code = 'cd_admin'
  AND NOT EXISTS (
    SELECT 1 FROM t_r_role_permission x WHERE x.role_id = r.id AND x.permission_id = p.id
  );
