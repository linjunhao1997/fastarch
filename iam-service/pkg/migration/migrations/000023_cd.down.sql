-- 000023_cd down：回滚 cd 应用接入（权限码、角色、用户绑定、应用）
DELETE FROM t_r_user_role WHERE role_id IN (SELECT id FROM t_role WHERE code = 'cd_admin');
DELETE FROM t_r_user_application WHERE application_id IN (SELECT id FROM t_application WHERE code = 'cd');
DELETE FROM t_r_role_permission WHERE permission_id IN (SELECT id FROM t_permission WHERE code LIKE 'cd.%');
DELETE FROM t_role WHERE code = 'cd_admin';
DELETE FROM t_permission WHERE code LIKE 'cd.%';
DELETE FROM t_application WHERE code = 'cd';
