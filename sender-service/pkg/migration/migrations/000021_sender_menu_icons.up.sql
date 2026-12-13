-- 000021 补齐 sender 菜单图标。
--
-- 背景：菜单种子里「发送记录」「消息模板」两条 icon 为空，侧边栏和菜单管理列表都显示成空白；
-- 「发送渠道」写的是 SendOutlined，但前端 MENU_ICONS 映射表里没有这个键，同样渲染不出图标。
-- 前端映射表已同时补 SendOutlined/FileTextOutlined/MessageOutlined。
--
-- 只填空值，不覆盖管理员后来自己设置的图标。
UPDATE `t_menu`
SET `icon` = 'FileTextOutlined', `version` = `version` + 1, `update_time` = NOW(3)
WHERE `path` = '/sender/records'
  AND (`icon` IS NULL OR `icon` = '');

UPDATE `t_menu`
SET `icon` = 'MessageOutlined', `version` = `version` + 1, `update_time` = NOW(3)
WHERE `path` = '/sender/templates'
  AND (`icon` IS NULL OR `icon` = '');
