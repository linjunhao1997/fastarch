-- 000015 菜单种子：发送渠道（/sender/channels）。
-- 幂等按 (application_id, path) 判重。
INSERT INTO `t_menu` (`id`,`parent_id`,`application_id`,`name`,`path`,`icon`,`sort`,`permission_code`,`status`,`version`,`created_by`,`updated_by`,`create_time`,`update_time`)
SELECT 2000000000000000005, 0, 2, '发送渠道', '/sender/channels', 'SendOutlined', 5, 'sender.channel.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3) FROM DUAL
WHERE NOT EXISTS (SELECT 1 FROM `t_menu` WHERE `application_id`=2 AND `path`='/sender/channels');
