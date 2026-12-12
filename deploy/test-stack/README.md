# 测试栈（fastarch-test）

用**克隆出来的测试库 + 独立命名空间**跑一套与平台栈隔离的完整环境，专门做破坏性验证
（建账号、发消息、发流水线、改官网），不碰 `fastarch-platform` 的 `*_dev` 数据。

## 一键起栈

```sh
export KUBECONFIG=/path/to/kubeconfig-dev.yaml
sh deploy/test-stack/up.sh          # 建命名空间、复制 Secret、改写配置、拉起 6 个 Deployment
sh deploy/test-stack/up.sh --delete # 拆栈（命名空间一起删）
```

`up.sh` 做的事：

- 建 `fastarch-test`（测试栈）与 `fastarch-tdev`（cd 发布目标）两个命名空间；
- 从平台栈复制 `iam-secrets` / `cd-secrets`（剥掉 resourceVersion/uid 再 apply）；
- 把 `deploy/*.yaml` 的命名空间、库名（`*_dev` → `*_test`）、IAM DNS、`ingress_domain` 改写后 apply；
- 剥掉 Ingress 与 ClusterRole(Binding)，另建 `fastarch-cd-test` 绑定（避免抢平台 cd 的权限）；
- 用 `admin-web/nginx.conf` 生成 `console-nginx` ConfigMap（命名空间替换后挂进控制台）；
- 把 `cd_test.t_environment` 的 `dev` 改成 `tdev`，发布只落到 `fastarch-tdev`。

## 克隆测试库

同实例克隆（`mysqldump --no-create-db` + 建库导入），源库是 `*_dev`，目标库是
`cd_test / fastarch_test / flow_test / home_test / sender_test`。备份与克隆脚本见
`.tmp/dump-dbs.sh`、`.tmp/clone-test-dbs.sh`（草稿区，不入库）。

## 访问

```sh
kubectl -n fastarch-test port-forward --address 0.0.0.0 svc/console 8090:80
```

浏览器开 `http://<host>:8090`，IAM 超管账号与平台栈相同（同一份 `iam-secrets`）。

## 已知约束

- 控制台 nginx 的 `location` 白名单必须覆盖所有后端前缀（缺一个就会静默回退成
  `index.html`，前端拿到 HTML 当 JSON 解析失败），新增服务时记得同步 `nginx.conf`。
- `fastarch-tdev` 是测试发布目标；`prod` 环境未改，仍走审批，避免误发。
