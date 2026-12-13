-- 000020 渠道类型改为字典配置。
--
-- 背景：控制台「新建渠道 / 按类型筛选」的类型选项原本硬编码在 ChannelsPage.tsx，
-- 以后要支持邮件、短信投递都得改前端发版。改成字典后，只要在字典管理里把对应类型
-- 启用/停用，控制台立刻跟着变，不需要发版。
--
-- feishu / webhook 是当前真正能投递的类型，保持启用；
-- email / sms / im / test 后端保留类型位但还没有真实投递实现，先停用：新建下拉不出现，
-- 只在筛选历史数据时按 label 展示，避免再建出「选了但实际发不出去」的渠道。
INSERT INTO `t_dict_type` (`id`, `code`, `application_id`, `name`, `remark`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000013, 'channel_type', t.`application_id`, '发送渠道类型',
       '新建/筛选渠道时的类型选项；停用的类型不出现在新建下拉', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM `t_dict_type` t
WHERE t.`code` = 'channel'
  AND NOT EXISTS (SELECT 1 FROM `t_dict_type` x WHERE x.`code` = 'channel_type');

INSERT INTO `t_dict_item` (`id`, `type_id`, `label`, `value`, `sort`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000301, (SELECT `id` FROM `t_dict_type` WHERE `code` = 'channel_type' LIMIT 1),
       '飞书群机器人', 'feishu', 1, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM DUAL
WHERE EXISTS (SELECT 1 FROM `t_dict_type` WHERE `code` = 'channel_type')
  AND NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE `id` = 2000000000000000301);

INSERT INTO `t_dict_item` (`id`, `type_id`, `label`, `value`, `sort`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000302, (SELECT `id` FROM `t_dict_type` WHERE `code` = 'channel_type' LIMIT 1),
       '通用 Webhook', 'webhook', 2, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM DUAL
WHERE EXISTS (SELECT 1 FROM `t_dict_type` WHERE `code` = 'channel_type')
  AND NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE `id` = 2000000000000000302);

INSERT INTO `t_dict_item` (`id`, `type_id`, `label`, `value`, `sort`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000303, (SELECT `id` FROM `t_dict_type` WHERE `code` = 'channel_type' LIMIT 1),
       '邮件（未实现投递）', 'email', 3, 'disabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM DUAL
WHERE EXISTS (SELECT 1 FROM `t_dict_type` WHERE `code` = 'channel_type')
  AND NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE `id` = 2000000000000000303);

INSERT INTO `t_dict_item` (`id`, `type_id`, `label`, `value`, `sort`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000304, (SELECT `id` FROM `t_dict_type` WHERE `code` = 'channel_type' LIMIT 1),
       '短信（未实现投递）', 'sms', 4, 'disabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM DUAL
WHERE EXISTS (SELECT 1 FROM `t_dict_type` WHERE `code` = 'channel_type')
  AND NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE `id` = 2000000000000000304);

INSERT INTO `t_dict_item` (`id`, `type_id`, `label`, `value`, `sort`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000305, (SELECT `id` FROM `t_dict_type` WHERE `code` = 'channel_type' LIMIT 1),
       'IM 通用（历史）', 'im', 5, 'disabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM DUAL
WHERE EXISTS (SELECT 1 FROM `t_dict_type` WHERE `code` = 'channel_type')
  AND NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE `id` = 2000000000000000305);

INSERT INTO `t_dict_item` (`id`, `type_id`, `label`, `value`, `sort`, `status`, `version`, `created_by`, `updated_by`, `create_time`, `update_time`)
SELECT 2000000000000000306, (SELECT `id` FROM `t_dict_type` WHERE `code` = 'channel_type' LIMIT 1),
       '测试（仅留痕）', 'test', 6, 'disabled', 1, 'system', 'system', NOW(3), NOW(3)
FROM DUAL
WHERE EXISTS (SELECT 1 FROM `t_dict_type` WHERE `code` = 'channel_type')
  AND NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE `id` = 2000000000000000306);
