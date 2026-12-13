-- 回滚：把飞书域名渠道退回 webhook 类型（与 000016 之前的历史数据一致）。
UPDATE `t_message_channel`
SET `type` = 'webhook'
WHERE `type` = 'feishu';
