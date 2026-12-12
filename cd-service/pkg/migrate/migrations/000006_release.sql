INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000007, 0, 5, '发布流水线', '/cd/pipelines', 'RocketOutlined', 7, 'cd.release.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000007);
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 5000000000000000008, 0, 5, '发布记录', '/cd/releases', 'HistoryOutlined', 8, 'cd.release.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE id = 5000000000000000008);
