-- 000013 发送渠道：可配置的投递出口（IM webhook / 邮件 / 短信）。
-- 宪法 XIV：无物理外键；审计字段服务端注入；业务型模型软删除（code 加删除后缀规避唯一键）。
CREATE TABLE IF NOT EXISTS `t_message_channel` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `application_id` bigint DEFAULT NULL,
  `namespace_id` bigint DEFAULT NULL,
  `code` varchar(64) NOT NULL,
  `name` varchar(64) NOT NULL,
  `type` varchar(32) NOT NULL DEFAULT 'webhook',
  `webhook_url` varchar(512) DEFAULT '',
  `secret` varchar(255) DEFAULT '',
  `enabled` tinyint(1) NOT NULL DEFAULT '1',
  `remark` varchar(255) DEFAULT '',
  `version` bigint DEFAULT '1',
  `is_deleted` tinyint(1) NOT NULL DEFAULT '0',
  `created_by` varchar(64) DEFAULT NULL,
  `updated_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_t_message_channel_ns_code` (`namespace_id`, `code`),
  KEY `idx_t_message_channel_type` (`type`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
