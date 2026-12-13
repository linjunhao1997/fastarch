-- 000021 回滚：只清掉本迁移写入的图标，不动管理员后来改过的值。
UPDATE `t_menu`
SET `icon` = '', `version` = `version` + 1, `update_time` = NOW(3)
WHERE `path` = '/sender/records' AND `icon` = 'FileTextOutlined';

UPDATE `t_menu`
SET `icon` = '', `version` = `version` + 1, `update_time` = NOW(3)
WHERE `path` = '/sender/templates' AND `icon` = 'MessageOutlined';
