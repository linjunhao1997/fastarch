# 故障演练镜像：容器起来就退出，用来验证发布失败链路
# （错误信息里的容器日志尾部 + 自动回滚上一版本）。
#
# 用法：建一条流水线，build_context 指向本目录，发到测试环境，
# 预期运行 failed、verify 阶段带「容器日志尾部：crash drill: ...」，
# 环境自动恢复上一版本。
FROM alpine:latest
CMD ["sh", "-c", "echo 'crash drill: app failed to start (exit 3)'; exit 3"]
