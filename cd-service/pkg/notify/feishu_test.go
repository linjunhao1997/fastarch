package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 签名算法必须和飞书一致，否则机器人开了签名校验就一律拒收。
func TestSignMatchesFeishuAlgorithm(t *testing.T) {
	got := Sign("1700000000", "WEEo1GNxdOySDqEf4qfklf")
	want := "hmKiM0pk+w2vLEt8ZFMYxknmT0Nk6ytuTq10+uWXDcY="
	if got != want {
		t.Fatalf("sign=%q want=%q", got, want)
	}
}

func TestNotifySendsSignedCard(t *testing.T) {
	var got map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	defer srv.Close()

	f := NewFeishu(srv.URL+"/open-apis/bot/v2/hook/token", "s3cret")
	f.now = func() time.Time { return time.Unix(1700000000, 0) }
	res, err := f.Notify(context.Background(), Message{Title: "发布失败", Level: "error", Lines: []string{"**流水线**：tprobe", "**环境**：tdev"}})
	if err != nil {
		t.Fatalf("notify: %v", err)
	}
	if res.Status != "sent" || res.Channel != "feishu" {
		t.Fatalf("结果不对：%+v", res)
	}
	if path != "/open-apis/bot/v2/hook/token" {
		t.Fatalf("path=%q", path)
	}
	if got["msg_type"] != "interactive" {
		t.Fatalf("msg_type=%v", got["msg_type"])
	}
	if got["timestamp"] != "1700000000" {
		t.Fatalf("timestamp=%v", got["timestamp"])
	}
	if got["sign"] != Sign("1700000000", "s3cret") {
		t.Fatalf("sign=%v", got["sign"])
	}
	card := got["card"].(map[string]any)
	header := card["header"].(map[string]any)
	if header["template"] != "red" {
		t.Fatalf("失败应该是红色标题栏，实际 %v", header["template"])
	}
	if !strings.Contains(header["title"].(map[string]any)["content"].(string), "发布失败") {
		t.Fatalf("标题不对：%v", header["title"])
	}
}

// 没配 secret 时不带时间戳/签名；飞书拒绝时要能看出原因。
func TestNotifyUnsignedAndRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["sign"]; ok {
			t.Errorf("没配 secret 不该带 sign")
		}
		_, _ = w.Write([]byte(`{"code":19021,"msg":"sign match fail or timestamp is not within one hour from current time"}`))
	}))
	defer srv.Close()

	f := NewFeishu(srv.URL, "")
	res, err := f.Notify(context.Background(), Message{Title: "发布失败", Level: "error", Lines: []string{"x"}})
	if err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("应当把飞书的拒绝原因带出来，实际 %v", err)
	}
	if res.Status != "failed" || !strings.Contains(res.Error, "19021") {
		t.Fatalf("失败结果应带原因：%+v", res)
	}
}

// 没配 webhook 时静默跳过，不能因为没开通知就报错。
func TestNotifyDisabledIsNoop(t *testing.T) {
	res, err := NewFeishu("", "").Notify(context.Background(), Message{Title: "x", Level: "error"})
	if err != nil {
		t.Fatalf("未配置时应跳过：%v", err)
	}
	if res.Status != "skipped" {
		t.Fatalf("未配置应标记 skipped：%+v", res)
	}
}
