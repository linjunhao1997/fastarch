-- 服务清单：非空即 monorepo 模式。
-- 老流水线（一条流水线 = 一个镜像）留空，行为完全不变；
-- 新流水线填 fastarch.yaml 后，cd 读清单发现服务，并按本次提交的变更只发布受影响的服务。
ALTER TABLE t_pipeline
    ADD COLUMN manifest VARCHAR(255) NOT NULL DEFAULT '' COMMENT '服务清单路径（相对仓库根）' AFTER notify_on_success;
