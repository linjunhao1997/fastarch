-- 回滚：按 path 删除（覆盖本迁移插入的行与历史人工录入的行）
DELETE FROM `t_menu` WHERE `application_id`=3 AND `path` IN ('/flow/members','/flow/menu_management','/flow/dict_management');
