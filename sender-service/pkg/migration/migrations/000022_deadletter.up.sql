-- 000022 投递异常（死信）台账 + 控制台入口。
--
-- 背景：投递改成 RabbitMQ 异步后，失败只有两种落点——记录停在 failed（可查可重发），
-- 或者消息体本身不合法被 worker 直接 ack 掉（连记录都没有，彻底消失）。
-- 这张表把「投递层放弃」统一留痕，控制台才能兜底：看见、重投或明确忽略。

CREATE TABLE IF NOT EXISTS `t_message_deadletter` (
  `id` bigint NOT NULL,
  `application_id` bigint DEFAULT NULL,
  `namespace_id` bigint NOT NULL DEFAULT '1',
  `record_id` bigint NOT NULL DEFAULT '0',
  `reason` varchar(32) NOT NULL DEFAULT '',
  `error` varchar(512) DEFAULT NULL,
  `payload` text,
  `status` varchar(16) NOT NULL DEFAULT 'new',
  `retry_count` int NOT NULL DEFAULT '0',
  `channel` varchar(32) DEFAULT NULL,
  `recipient` varchar(255) DEFAULT NULL,
  `template_code` varchar(64) DEFAULT NULL,
  `version` bigint DEFAULT NULL,
  `is_deleted` tinyint(1) NOT NULL DEFAULT '0',
  `created_by` varchar(64) DEFAULT NULL,
  `updated_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_dead_letter_namespace_status` (`namespace_id`, `status`),
  KEY `idx_dead_letter_record_id` (`record_id`),
  KEY `idx_dead_letter_create_time` (`create_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 菜单：投递异常（放在发送记录之后）
-- 主键沿用 sender 菜单 20000000000000000xx 段，0004/0005 已被字典管理、发送渠道占用，取 0006。
INSERT INTO t_menu (id, parent_id, application_id, name, path, icon, sort, permission_code, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000006, 0, 2, '投递异常', '/sender/dead-letters', 'WarningOutlined', 3, 'sender.deadletter.list', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_menu WHERE path = '/sender/dead-letters');

-- 字典：死信原因（下拉可配置，别把值写死在页面里；值与 model.DeadReasonXxx 一致）
INSERT INTO t_dict_type (id, code, application_id, name, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000015, 'dead_reason', 2, '投递异常原因', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_type WHERE code = 'dead_reason');
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000401, 2000000000000000015, '重试耗尽', 'retry_exhausted', 1, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000401);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000402, 2000000000000000015, '记录不存在', 'record_missing', 2, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000402);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000403, 2000000000000000015, '消息体非法', 'payload_invalid', 3, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000403);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000404, 2000000000000000015, '渠道不可用', 'channel_unavailable', 4, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000404);

-- 字典：死信处理状态
INSERT INTO t_dict_type (id, code, application_id, name, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000016, 'dead_status', 2, '投递异常状态', 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_type WHERE code = 'dead_status');
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000411, 2000000000000000016, '待处理', 'new', 1, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000411);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000412, 2000000000000000016, '已重投', 'requeued', 2, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000412);
INSERT INTO t_dict_item (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000413, 2000000000000000016, '已忽略', 'discarded', 3, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM t_dict_item WHERE id = 2000000000000000413);
