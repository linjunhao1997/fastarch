package k8s

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// 发布目标命名空间是新建的，平台那份手工 Secret 不跟过去；
// 凭据要在部署前自己写进目标命名空间，Pod 才不会卡在 ImagePullBackOff。
func TestEnsureDockerConfigSecret(t *testing.T) {
	cs := fake.NewSimpleClientset()
	c := &Client{cs: cs}
	ctx := context.Background()

	if err := c.EnsureDockerConfigSecret(ctx, "fastarch-tdev", "harbor-pull", "172.17.0.1:5000", "robot", "pwd"); err != nil {
		t.Fatalf("首次写入失败：%v", err)
	}
	got, err := cs.CoreV1().Secrets("fastarch-tdev").Get(ctx, "harbor-pull", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("读取 Secret 失败：%v", err)
	}
	if got.Type != corev1.SecretTypeDockerConfigJson {
		t.Fatalf("类型不对：%s", got.Type)
	}
	var payload struct {
		Auths map[string]struct {
			Auth string `json:"auth"`
		} `json:"auths"`
	}
	if err := json.Unmarshal(got.Data[corev1.DockerConfigJsonKey], &payload); err != nil {
		t.Fatalf("内容不是合法 dockerconfigjson：%v", err)
	}
	want := base64.StdEncoding.EncodeToString([]byte("robot:pwd"))
	if payload.Auths["172.17.0.1:5000"].Auth != want {
		t.Fatalf("auth 不对：%s", payload.Auths["172.17.0.1:5000"].Auth)
	}

	// 凭据轮换要能覆盖旧值，而不是报已存在。
	if err := c.EnsureDockerConfigSecret(ctx, "fastarch-tdev", "harbor-pull", "172.17.0.1:5000", "robot", "pwd2"); err != nil {
		t.Fatalf("覆盖写入失败：%v", err)
	}
	got, _ = cs.CoreV1().Secrets("fastarch-tdev").Get(ctx, "harbor-pull", metav1.GetOptions{})
	_ = json.Unmarshal(got.Data[corev1.DockerConfigJsonKey], &payload)
	if payload.Auths["172.17.0.1:5000"].Auth == want {
		t.Fatal("凭据没有更新")
	}

	// 没有账号密码时静默跳过，不能因为没配凭据就阻断发布。
	if err := c.EnsureDockerConfigSecret(ctx, "fastarch-tdev", "harbor-pull", "172.17.0.1:5000", "", ""); err != nil {
		t.Fatalf("空凭据应跳过，实际报错：%v", err)
	}
}
