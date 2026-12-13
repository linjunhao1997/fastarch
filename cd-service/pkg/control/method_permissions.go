package control

// methodPermissions 是 gRPC full method → 所需权限码的映射（fail-closed：未登记方法拒绝）。
// 权限码是唯一授权词汇（GLOSSARY），cd 服务段隔离；种子见 IAM 迁移 000023。
var methodPermissions = map[string][]string{
	"/cd.v1.ContainerService/ListContainers":      {"cd.container.list"},
	"/cd.v1.ContainerService/GetContainer":        {"cd.container.get"},
	"/cd.v1.ContainerService/StartContainer":      {"cd.container.start"},
	"/cd.v1.ContainerService/StopContainer":       {"cd.container.stop"},
	"/cd.v1.ContainerService/RestartContainer":    {"cd.container.restart"},
	"/cd.v1.ContainerService/RemoveContainer":     {"cd.container.remove"},
	"/cd.v1.ContainerService/StreamContainerLogs": {"cd.container.logs"},
	"/cd.v1.ContainerService/ExecContainer":       {"cd.container.exec"},
	"/cd.v1.ContainerService/ListImages":          {"cd.image.list"},
	"/cd.v1.ContainerService/RemoveImage":         {"cd.image.remove"},
	"/cd.v1.ContainerService/BuildImage":          {"cd.image.build"},

	"/cd.v1.ClusterService/ListClusters":        {"cd.cluster.list"},
	"/cd.v1.ClusterService/GetClusterSummary":   {"cd.cluster.summary"},
	"/cd.v1.ClusterService/ListNamespaces":      {"cd.namespace.list"},
	"/cd.v1.ClusterService/ListNodes":           {"cd.node.list"},
	"/cd.v1.ClusterService/ListWorkloads":       {"cd.workload.list"},
	"/cd.v1.ClusterService/GetWorkloadManifest": {"cd.workload.list"},
	"/cd.v1.ClusterService/GetWorkloadSpec":     {"cd.workload.list"},
	"/cd.v1.ClusterService/UpdateWorkloadSpec":  {"cd.workload.spec.update"},
	"/cd.v1.ClusterService/CreateWorkload":      {"cd.workload.create"},
	"/cd.v1.ClusterService/ScaleWorkload":       {"cd.workload.scale"},
	"/cd.v1.ClusterService/RestartWorkload":     {"cd.workload.restart"},
	"/cd.v1.ClusterService/DeleteWorkload":      {"cd.workload.delete"},
	"/cd.v1.ClusterService/ListPods":            {"cd.pod.list"},
	"/cd.v1.ClusterService/DeletePod":           {"cd.pod.delete"},
	"/cd.v1.ClusterService/StreamPodLogs":       {"cd.pod.logs"},
	"/cd.v1.ClusterService/ExecPod":             {"cd.pod.exec"},
	"/cd.v1.ClusterService/ListEvents":          {"cd.event.list"},

	"/cd.v1.MenuService/CreateMenu":   {"cd.menu.create"},
	"/cd.v1.MenuService/GetMenu":      {"cd.menu.get"},
	"/cd.v1.MenuService/ListMenuTree": {"cd.menu.list"},
	"/cd.v1.MenuService/UpdateMenu":   {"cd.menu.update"},
	"/cd.v1.MenuService/DeleteMenu":   {"cd.menu.delete"},

	"/cd.v1.DictService/CreateDictType":        {"cd.dict.create"},
	"/cd.v1.DictService/UpdateDictType":        {"cd.dict.update"},
	"/cd.v1.DictService/DeleteDictType":        {"cd.dict.delete"},
	"/cd.v1.DictService/ListDictTypes":         {"cd.dict.list"},
	"/cd.v1.ReleaseService/ListPipelines":      {"cd.release.list"},
	"/cd.v1.ReleaseService/CreatePipeline":     {"cd.pipeline.manage"},
	"/cd.v1.ReleaseService/UpdatePipeline":     {"cd.pipeline.manage"},
	"/cd.v1.ReleaseService/DisablePipeline":    {"cd.pipeline.manage"},
	"/cd.v1.ReleaseService/ListEnvironments":   {"cd.release.list"},
	"/cd.v1.ReleaseService/ListRuns":           {"cd.release.list"},
	"/cd.v1.ReleaseService/GetRun":             {"cd.release.get"},
	"/cd.v1.ReleaseService/CreateRun":          {"cd.release.create"},
	"/cd.v1.ReleaseService/ApproveRun":         {"cd.release.approve"},
	"/cd.v1.ReleaseService/RejectRun":          {"cd.release.reject"},
	// 重试本质是再发一次发布，沿用 create 权限，不额外加权限码。
	"/cd.v1.ReleaseService/RetryRun":           {"cd.release.create"},
	// 通知重发是「把同一条消息再投一次」，同属发布动作，沿用 create 权限。
	"/cd.v1.ReleaseService/RetryNotify":        {"cd.release.create"},
	"/cd.v1.ReleaseService/Rollback":           {"cd.release.rollback"},
	"/cd.v1.ReleaseService/ListWebhookEvents":  {"cd.webhook.list"},
	"/cd.v1.ReleaseService/GetReleaseOverview": {"cd.release.list"},
	"/cd.v1.ReleaseService/ListGitRepos":       {"cd.pipeline.manage"},
	"/cd.v1.ReleaseService/ListGitBranches":    {"cd.pipeline.manage"},

	"/cd.v1.DictService/CreateDictItem": {"cd.dict.create"},
	"/cd.v1.DictService/UpdateDictItem": {"cd.dict.update"},
	"/cd.v1.DictService/DeleteDictItem": {"cd.dict.delete"},
	"/cd.v1.DictService/ListDictItems":  {"cd.dict.list"},
}

// authOnlyMethods 仅需登录态、不判权的方法（纯码门槛：菜单由前端按码过滤，
// 服务端返回全量启用菜单，ADR 0004）。
var authOnlyMethods = map[string]struct{}{
	"/cd.v1.MenuService/ListMyMenuTree": {},
}

// MethodPermsFor 供 authz 拦截器注入：full method → 所需权限码，未登记返回 nil（fail-closed）。
func MethodPermsFor(fullMethod string) []string {
	return methodPermissions[fullMethod]
}

// AuthOnlyMethods 供 authz 拦截器注入：仅需登录态、不判权的方法集合（返回副本）。
func AuthOnlyMethods() map[string]struct{} {
	out := make(map[string]struct{}, len(authOnlyMethods))
	for k := range authOnlyMethods {
		out[k] = struct{}{}
	}
	return out
}
