-- 运行记录上的通知投递结果：控制台在「运行详情」里直接看通知有没有发出去，
-- 不用跨应用去消息中心按接收对象翻发送记录。
--
-- 与运行状态解耦：通知失败只写 notify_*，不改 t_run.status。
ALTER TABLE t_run
    ADD COLUMN notify_status VARCHAR(16) NOT NULL DEFAULT '' COMMENT 'pending/sent/failed/skipped' AFTER finished_at,
    ADD COLUMN notify_channel VARCHAR(64) NOT NULL DEFAULT '' COMMENT '消息中心渠道 code' AFTER notify_status,
    ADD COLUMN notify_record_id BIGINT NOT NULL DEFAULT 0 COMMENT '消息中心发送记录 id' AFTER notify_channel,
    ADD COLUMN notify_error VARCHAR(512) NOT NULL DEFAULT '' COMMENT '最近一次通知失败原因' AFTER notify_record_id,
    ADD COLUMN notify_retry_count INT NOT NULL DEFAULT 0 COMMENT '消息中心已自动重试次数' AFTER notify_error,
    ADD COLUMN notify_time DATETIME(3) NULL COMMENT '通知结果落定时间' AFTER notify_retry_count;

CREATE INDEX idx_t_run_notify_status ON t_run (notify_status);
