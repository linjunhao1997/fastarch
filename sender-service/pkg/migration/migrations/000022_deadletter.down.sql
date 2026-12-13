-- 000022 回滚：删表与本次写入的菜单/字典（不动其他迁移的数据）。
DROP TABLE IF EXISTS `t_message_deadletter`;

DELETE FROM `t_menu` WHERE `path` = '/sender/dead-letters';

DELETE FROM `t_dict_item` WHERE `id` IN (2000000000000000401, 2000000000000000402, 2000000000000000403,
                                        2000000000000000404, 2000000000000000411, 2000000000000000412,
                                        2000000000000000413);
DELETE FROM `t_dict_type` WHERE `id` IN (2000000000000000015, 2000000000000000016);
