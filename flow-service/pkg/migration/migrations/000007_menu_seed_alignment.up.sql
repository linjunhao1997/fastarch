-- 000007 菜单种子补齐（2026-12-13 文档/代码审计）：
-- ① /flow/members（成员与角色）此前只在运行库人工录入，迁移不可复现——全新环境侧栏缺该入口；
-- ② /flow/menu_management、/flow/dict_management 前端路由子树已注册（shared 菜单/字典配置页），但缺菜单种子。
-- 幂等按 (application_id, path) 判重：运行库已存在的人工行 id 与本迁移不同，按 id 判重会插入重复菜单。
INSERT INTO `t_menu` (`id`,`parent_id`,`application_id`,`name`,`path`,`icon`,`sort`,`permission_code`,`status`,`version`,`created_by`,`create_time`,`update_time`)
SELECT 3000000000000000003,0,3,'成员与角色','/flow/members','TeamOutlined',3,'flow.member.get','enabled',0,'system',NOW(3),NOW(3) FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM `t_menu` WHERE `application_id`=3 AND `path`='/flow/members');
INSERT INTO `t_menu` (`id`,`parent_id`,`application_id`,`name`,`path`,`icon`,`sort`,`permission_code`,`status`,`version`,`created_by`,`create_time`,`update_time`)
SELECT 3000000000000000004,0,3,'菜单管理','/flow/menu_management','MenuOutlined',4,'flow.menu.list','enabled',0,'system',NOW(3),NOW(3) FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM `t_menu` WHERE `application_id`=3 AND `path`='/flow/menu_management');
INSERT INTO `t_menu` (`id`,`parent_id`,`application_id`,`name`,`path`,`icon`,`sort`,`permission_code`,`status`,`version`,`created_by`,`create_time`,`update_time`)
SELECT 3000000000000000005,0,3,'字典管理','/flow/dict_management','BookOutlined',5,'flow.dict.list','enabled',0,'system',NOW(3),NOW(3) FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM `t_menu` WHERE `application_id`=3 AND `path`='/flow/dict_management');
