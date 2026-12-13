-- 000016 模板-渠道绑定：一个模板可以挂多个可用渠道（顺序即优先级）。
-- 发送时不指定渠道就取第一个；指定了必须在这张表里，避免模板被乱发到没配的出口。
CREATE TABLE IF NOT EXISTS `t_message_template_channel` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `template_id` bigint NOT NULL,
  `channel_code` varchar(64) NOT NULL,
  `sort` int NOT NULL DEFAULT '0',
  `create_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_t_message_template_channel` (`template_id`, `channel_code`),
  KEY `idx_t_message_template_channel_code` (`channel_code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
