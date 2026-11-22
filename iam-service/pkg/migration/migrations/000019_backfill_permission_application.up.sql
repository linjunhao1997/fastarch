-- 000019 回填历史权限码的归属应用：000009 补种的 iam.user.assign_applications
-- 在 000007 加列之后插入，未写 application_id，留下 NULL（列表“所属应用”空白）。
-- 统一按权限码服务段回填到对应启用应用，幂等。
UPDATE `t_permission` p
JOIN `t_application` a ON a.`code` = SUBSTRING_INDEX(p.`code`, '.', 1)
SET p.`application_id` = a.`id`
WHERE p.`application_id` IS NULL
  AND a.`status` = 'enabled';
