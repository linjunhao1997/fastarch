-- 000012 菜单种子补齐（2026-12-13 文档/代码审计）：
-- /sender/menu_management、/sender/dict_management 前端路由子树已注册（shared 菜单/字典配置页），
-- 但缺菜单种子导致侧栏无入口（对照 cd-service 000005_control.sql 的同名菜单）。
-- 幂等按 (application_id, path) 判重。
INSERT INTO `t_menu` (`id`,`parent_id`,`application_id`,`name`,`path`,`icon`,`sort`,`permission_code`,`status`,`version`,`created_by`,`updated_by`,`create_time`,`update_time`)
SELECT 2000000000000000003, 0, 2, '菜单管理', '/sender/menu_management', 'MenuOutlined', 3, 'sender.menu.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3) FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM `t_menu` WHERE `application_id`=2 AND `path`='/sender/menu_management');
INSERT INTO `t_menu` (`id`,`parent_id`,`application_id`,`name`,`path`,`icon`,`sort`,`permission_code`,`status`,`version`,`created_by`,`updated_by`,`create_time`,`update_time`)
SELECT 2000000000000000004, 0, 2, '字典管理', '/sender/dict_management', 'BookOutlined', 4, 'sender.dict.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3) FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM `t_menu` WHERE `application_id`=2 AND `path`='/sender/dict_management');
