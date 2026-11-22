INSERT INTO `t_pipeline`
(`id`, `code`, `name`, `image`, `build_context`, `container_port`, `health_path`, `description`, `enabled`, `create_time`, `update_time`)
SELECT 1, 'demo-web', 'CICD Demo Web', 'cicd/demo-web', 'cd-service/examples/demo-web', 80, '/healthz',
       '静态站点示例：构建镜像、部署到 dev/prod、验证访问与回滚', 1, NOW(3), NOW(3)
FROM DUAL WHERE NOT EXISTS (SELECT 1 FROM `t_pipeline` WHERE `code` = 'demo-web');

INSERT INTO `t_environment`
(`id`, `code`, `name`, `runtime`, `url`, `port`, `requires_approval`, `current_release_id`, `previous_release_id`, `current_version`, `previous_version`, `status`, `create_time`, `update_time`)
SELECT 1, 'dev', '开发环境', 'wslc', 'http://127.0.0.1:8088', 8088, 0, 0, 0, '', '', 'ready', NOW(3), NOW(3)
FROM DUAL WHERE NOT EXISTS (SELECT 1 FROM `t_environment` WHERE `code` = 'dev');

INSERT INTO `t_environment`
(`id`, `code`, `name`, `runtime`, `url`, `port`, `requires_approval`, `current_release_id`, `previous_release_id`, `current_version`, `previous_version`, `status`, `create_time`, `update_time`)
SELECT 2, 'prod', '生产环境', 'wslc', 'http://127.0.0.1:8089', 8089, 1, 0, 0, '', '', 'ready', NOW(3), NOW(3)
FROM DUAL WHERE NOT EXISTS (SELECT 1 FROM `t_environment` WHERE `code` = 'prod');
