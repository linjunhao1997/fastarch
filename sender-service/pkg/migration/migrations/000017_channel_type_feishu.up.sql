-- 000017 渠道类型收敛：历史上飞书群机器人被记成 webhook，语义不准，回填成 feishu。
-- 只改飞书域名，其它自定义 webhook 保持 webhook 不动。
UPDATE `t_message_channel`
SET `type` = 'feishu'
WHERE `type` = 'webhook'
  AND (`webhook_url` LIKE '%feishu.cn%' OR `webhook_url` LIKE '%larksuite.com%');
