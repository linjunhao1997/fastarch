-- 阶段与产物可追踪：
--   t_run_stage 补 seq（阶段顺序）与 outputs_json（结构化产出摘要）
--   t_artifact  记每一次运行产生的产物：源码提交、镜像（含 digest）、部署目标、入口地址
-- 阶段日志已经按偏移切片落在 t_run_stage.log，这里只补「顺序 + 结构化产出 + 产物台账」。

ALTER TABLE t_run_stage
  ADD COLUMN seq INT NOT NULL DEFAULT 0 AFTER run_id,
  ADD COLUMN outputs_json TEXT AFTER error;

CREATE TABLE IF NOT EXISTS t_artifact (
  id BIGINT PRIMARY KEY AUTO_INCREMENT COMMENT '主键',
  run_id BIGINT NOT NULL COMMENT '所属运行',
  stage VARCHAR(32) NOT NULL DEFAULT '' COMMENT '产生该产物的阶段',
  kind VARCHAR(32) NOT NULL COMMENT 'commit / image / deployment / endpoint',
  name VARCHAR(128) NOT NULL DEFAULT '' COMMENT '产物名（同一次运行内按 kind+name 唯一）',
  ref VARCHAR(512) NOT NULL DEFAULT '' COMMENT '引用值：提交 SHA、镜像地址、工作负载、URL',
  digest VARCHAR(160) NOT NULL DEFAULT '' COMMENT '镜像 digest（registry 返回的 sha256）',
  size_bytes BIGINT NOT NULL DEFAULT 0 COMMENT '体积（镜像层总大小，未知为 0）',
  meta_json TEXT COMMENT '附加信息（分支、tag、命名空间、状态码等）',
  create_time DATETIME(3) NOT NULL,
  update_time DATETIME(3) NOT NULL,
  UNIQUE KEY uk_run_kind_name (run_id, kind, name),
  KEY idx_run (run_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='运行产物台账';
