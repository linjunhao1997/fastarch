package k8s

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// 发布失败时要把「健康检查不通」还原成 Pod 侧原因，否则界面只有 connection refused。
func TestPodDiagnosisSummarizesWaitingReason(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "cicd-demo-tdev-abc", Namespace: "fastarch-tdev", Labels: map[string]string{"app": "cicd-demo-tdev"}},
		Status: corev1.PodStatus{
			Phase: corev1.PodPending,
			ContainerStatuses: []corev1.ContainerStatus{{
				Name: "app",
				State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
					Reason:  "ImagePullBackOff",
					Message: `Back-off pulling image "172.17.0.1:5000/fastarch/demo:1"`,
				}},
			}},
		},
	}
	other := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "unrelated-xyz", Namespace: "fastarch-tdev", Labels: map[string]string{"app": "unrelated"}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
	c := &Client{cs: fake.NewSimpleClientset(pod, other)}

	summary := c.PodIssues(context.Background(), "fastarch-tdev", "cicd-demo-tdev")
	if !strings.Contains(summary, "ImagePullBackOff") || !strings.Contains(summary, "cicd-demo-tdev-abc") {
		t.Fatalf("摘要没带出关键原因：%q", summary)
	}
	if strings.Contains(summary, "unrelated") {
		t.Fatalf("不该把无关工作负载算进来：%q", summary)
	}
	// 正常时返回空串，调用方据此决定不追加诊断。
	cs := fake.NewSimpleClientset(other)
	c2 := &Client{cs: cs}
	if got := c2.PodIssues(context.Background(), "fastarch-tdev", "unrelated"); got != "" {
		t.Fatalf("健康工作负载不该有摘要：%q", got)
	}
}
