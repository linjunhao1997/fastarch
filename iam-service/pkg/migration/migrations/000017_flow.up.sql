-- 000017 flow-service 第三宿主接入（ADR 0003/0005/0008）：flow 应用注册 + flow.* 权限码种子。
-- 菜单/字典数据归 flow 自持库（不在 IAM）；IAM 只登记应用与权限码（授权词汇归 IAM）。
-- 幂等：INSERT ... WHERE NOT EXISTS。

-- 1) flow 应用（固定 id=3 供 flow 库跨库弱引用 application_id；
--    secret_hash 为 dev secret 明文 'flow-dev-secret-please-change-in-prod' 的 sha256 hex，
--    生产经应用管理页重置密钥，dev 明文不入仓）。
INSERT INTO t_application (id, app_id, code, name, secret_hash, status, version, created_by, updated_by, create_time, update_time)
SELECT 3, '3', 'flow', '任务工作台', '07417b0852e2b80659b660083ac0736a839c1c14561f7ffd89aa1bd7a819fbfc', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_application WHERE code = 'flow');

-- 2) 成员域
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.member.get', '我的身份', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.member.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.member.switch', '切换角色', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.member.switch');

-- 3) 任务域
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.task.list', '任务列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.task.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.task.get', '任务详情', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.task.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.task.create', '创建任务', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.task.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.task.close', '完成任务', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.task.close');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.task.discard', '作废任务', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.task.discard');

-- 4) 问题域
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.question.list', '问题列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.question.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.question.raise', '提出问题', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.question.raise');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.question.escalate', '升级问题', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.question.escalate');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.question.answer', '闭环问题', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.question.answer');

-- 5) 留痕域
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.event.list', '留痕列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.event.list');

-- 6) 菜单/字典域（flow 自持菜单表，权限码仍登记在 IAM）
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.menu.create', '菜单创建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.menu.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.menu.get', '菜单查询', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.menu.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.menu.list', '菜单列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.menu.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.menu.update', '菜单更新', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.menu.update');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.menu.delete', '菜单删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.menu.delete');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.dict.create', '字典创建', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.dict.create');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.dict.get', '字典查询', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.dict.get');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.dict.list', '字典列表', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.dict.list');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.dict.update', '字典更新', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.dict.update');
INSERT INTO t_permission (code, name, type, description, status, version, created_by, updated_by, create_time, update_time, application_id)
SELECT 'flow.dict.delete', '字典删除', 'api', '', 'enabled', 1, 'system', 'system', NOW(3), NOW(3), (SELECT id FROM t_application WHERE code = 'flow')
WHERE NOT EXISTS (SELECT 1 FROM t_permission WHERE code = 'flow.dict.delete');
