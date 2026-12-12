-- 工作负载的「期望状态」：端口、副本数、镜像、资源这些通用配置存在 cd 里，
-- 发布/对比 YAML 都以这张表为准；集群里实际对象通过 K8s API 回读。
CREATE TABLE IF NOT EXISTS t_workload_spec (
  id BIGINT PRIMARY KEY AUTO_INCREMENT COMMENT '主键',
  namespace VARCHAR(64) NOT NULL COMMENT '命名空间',
  name VARCHAR(128) NOT NULL COMMENT '工作负载名',
  kind VARCHAR(32) NOT NULL DEFAULT 'deployment' COMMENT 'deployment/statefulset/daemonset',
  app_code VARCHAR(64) NOT NULL DEFAULT '' COMMENT '归属应用编码',
  image VARCHAR(255) NOT NULL DEFAULT '' COMMENT '期望镜像（含 tag）',
  replicas INT NOT NULL DEFAULT 1 COMMENT '期望副本数',
  container_port INT NOT NULL DEFAULT 80 COMMENT '主容器端口（探针/Service 用）',
  service_port INT NOT NULL DEFAULT 80 COMMENT 'Service 端口',
  health_path VARCHAR(128) NOT NULL DEFAULT '' COMMENT '就绪探针路径，空表示不配探针',
  ingress_host VARCHAR(255) NOT NULL DEFAULT '' COMMENT '入口域名，空表示不建 Ingress',
  image_pull_secret VARCHAR(64) NOT NULL DEFAULT '' COMMENT '拉取私有镜像的 Secret 名',
  env_json TEXT COMMENT '环境变量 JSON',
  resources_json TEXT COMMENT '资源配额 JSON（cpu/memory 的 requests/limits）',
  labels_json TEXT COMMENT '额外标签 JSON',
  source VARCHAR(32) NOT NULL DEFAULT 'platform' COMMENT 'platform=只登记，pipeline=由 cd 发布',
  create_time DATETIME(3) NOT NULL,
  update_time DATETIME(3) NOT NULL,
  UNIQUE KEY uk_namespace_name (namespace, name),
  KEY idx_source (source)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='工作负载期望状态';

-- 平台自身的 6 个工作负载：只登记，apply 仍走 kubectl（cd 管自己会有自举问题）
INSERT INTO t_workload_spec
  (namespace, name, kind, app_code, image, replicas, container_port, service_port, health_path, ingress_host, source, create_time, update_time)
VALUES
  ('fastarch-platform', 'console', 'deployment', 'console', 'airepo/fastarch-console:1', 1, 80,   80,   '',        'console.fastarch.local', 'platform', NOW(3), NOW(3)),
  ('fastarch-platform', 'cd',      'deployment', 'cd',      'airepo/fastarch-cd:1',      1, 8085, 8085, '/healthz', '',                      'platform', NOW(3), NOW(3)),
  ('fastarch-platform', 'iam',     'deployment', 'iam',     'airepo/fastarch-iam:1',     1, 18081,18081,'/healthz', '',                      'platform', NOW(3), NOW(3)),
  ('fastarch-platform', 'sender',  'deployment', 'sender',  'airepo/fastarch-sender:1',  1, 8081, 8081, '/healthz', '',                      'platform', NOW(3), NOW(3)),
  ('fastarch-platform', 'flow',    'deployment', 'flow',    'airepo/fastarch-flow:1',    1, 8082, 8082, '/healthz', '',                      'platform', NOW(3), NOW(3)),
  ('fastarch-platform', 'home',    'deployment', 'home',    'airepo/fastarch-home:1',    1, 8083, 8083, '/healthz', '',                      'platform', NOW(3), NOW(3))
ON DUPLICATE KEY UPDATE update_time = update_time;
