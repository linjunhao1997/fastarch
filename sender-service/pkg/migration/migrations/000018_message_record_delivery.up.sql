-- 000018 投递可靠性：幂等键 + 重试调度字段。
--
-- 背景：发送接口原来是「落 pending → 同步投递 → 回写」，投递失败就永久停在 failed，
-- 进程重启也可能留下孤立的 pending。这里把「调度状态」落到记录上，队列（RabbitMQ）
-- 只负责触发，事实状态始终以库表为准。
--
-- dedupe_key 由调用方给（如 cd-run-96-cd_release_failed:feishu），唯一键允许 NULL：
-- 历史记录与不需要幂等的调用不受影响，只有显式带键的调用才去重。
ALTER TABLE `t_message_record`
  ADD COLUMN `dedupe_key` varchar(128) DEFAULT NULL COMMENT '幂等键：同命名空间同键同渠道只投一次',
  ADD COLUMN `retry_count` int NOT NULL DEFAULT '0' COMMENT '已自动重试次数',
  ADD COLUMN `next_retry_at` datetime(3) DEFAULT NULL COMMENT '下次重试时间，空表示未安排',
  ADD COLUMN `last_error` varchar(512) NOT NULL DEFAULT '' COMMENT '最近一次失败原因（成功后保留）',
  ADD UNIQUE KEY `uk_t_message_record_dedupe` (`namespace_id`, `dedupe_key`),
  ADD KEY `idx_t_message_record_dispatch` (`send_status`, `next_retry_at`);

-- 字典补两个状态：重试中（可自动恢复）与失败（终态，需人工重发）。
INSERT INTO `t_dict_item` (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000203, 2000000000000000012, '重试中', 'retrying', 3, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE id = 2000000000000000203);
INSERT INTO `t_dict_item` (id, type_id, label, value, sort, status, version, created_by, updated_by, create_time, update_time)
SELECT 2000000000000000204, 2000000000000000012, '失败', 'failed', 4, 'enabled', 1, 'system', 'system', NOW(3), NOW(3)
WHERE NOT EXISTS (SELECT 1 FROM `t_dict_item` WHERE id = 2000000000000000204);
