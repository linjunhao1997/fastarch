-- 清理遗留的「超级管理员」僵尸角色。
--
-- 背景：000014 把超管判定从 code='admin' 改成 is_super_admin 标志后，
-- 早期种下的 code='super_admin' 角色既没有 is_super_admin 标志，也没有任何
-- t_r_role_permission 授权。它仍然出现在角色下拉里，管理员按名字选中后
-- 建出来的账号零权限（实测：登录后所有接口 403），是个纯坑。
--
-- 处理：把绑在它上面的用户改绑到同一应用的真正超管角色，再删掉这枚空壳角色。

INSERT IGNORE INTO t_r_user_role (user_id, role_id)
SELECT DISTINCT ur.user_id, sa.id
FROM t_r_user_role ur
         JOIN t_role legacy ON legacy.id = ur.role_id
                          AND legacy.code = 'super_admin'
                          AND legacy.is_super_admin = 0
         JOIN t_role sa ON sa.application_id = legacy.application_id
                       AND sa.is_super_admin = 1
WHERE NOT EXISTS (SELECT 1 FROM t_r_role_permission rp WHERE rp.role_id = legacy.id);

DELETE ur
FROM t_r_user_role ur
         JOIN t_role legacy ON legacy.id = ur.role_id
                          AND legacy.code = 'super_admin'
                          AND legacy.is_super_admin = 0
WHERE NOT EXISTS (SELECT 1 FROM t_r_role_permission rp WHERE rp.role_id = legacy.id);

DELETE
FROM t_role
WHERE code = 'super_admin'
  AND is_super_admin = 0
  AND NOT EXISTS (SELECT 1 FROM t_r_role_permission rp WHERE rp.role_id = t_role.id);
