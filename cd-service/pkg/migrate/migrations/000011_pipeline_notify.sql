-- 流水线级「成功也通知」开关：默认关闭，控制台可逐条打开。
ALTER TABLE t_pipeline
    ADD COLUMN notify_on_success TINYINT(1) NOT NULL DEFAULT 0 COMMENT '成功发布也推送通知' AFTER webhook_environment;
