DELETE FROM t_r_role_permission
WHERE permission_id IN (SELECT id FROM t_permission WHERE code = 'cd.pipeline.manage');

DELETE FROM t_permission WHERE code = 'cd.pipeline.manage';
