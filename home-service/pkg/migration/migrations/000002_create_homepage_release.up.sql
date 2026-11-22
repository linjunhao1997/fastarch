-- 000002 首页发布快照：每次发布/回滚写一条，单应用最多保留 20 条。
-- 无物理外键；审计字段服务端注入。
CREATE TABLE IF NOT EXISTS `t_homepage_release` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `application_id` bigint NOT NULL,
  `version` bigint NOT NULL,
  `content_json` longtext,
  `published_at` datetime(3) DEFAULT NULL,
  `operator` varchar(64) DEFAULT NULL,
  `note` varchar(255) DEFAULT NULL,
  `created_by` varchar(64) DEFAULT NULL,
  `create_time` datetime(3) DEFAULT NULL,
  `update_time` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_t_homepage_release_app_version` (`application_id`,`version`),
  KEY `idx_t_homepage_release_app_time` (`application_id`,`published_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 回填当前线上版本，保证上线后历史抽屉至少有一条可回滚记录。
INSERT INTO `t_homepage_release`
  (`application_id`,`version`,`content_json`,`published_at`,`operator`,`note`,`created_by`,`create_time`,`update_time`)
SELECT `application_id`,`version`,`published_json`,`published_at`,`updated_by`,'初始版本','system',NOW(3),NOW(3)
FROM `t_homepage`
WHERE `application_id`=4 AND `published_json` IS NOT NULL AND `published_json` <> ''
  AND NOT EXISTS (
    SELECT 1 FROM `t_homepage_release` r
    WHERE r.`application_id`=`t_homepage`.`application_id` AND r.`version`=`t_homepage`.`version`
  );
