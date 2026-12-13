package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// sender 的通知要按模板 code + 变量发出去，且 token 只换一次。
// IAM 用 protojson 回包，expiresIn 是字符串（"7200"），解析不能踩坑。
func TestSenderRendersByTemplate(t *testing.T) {
	var tokenCalls int32
	var got map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/authentication/credential-auth", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&tokenCalls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"accessToken": "tok-1",
			"expiresIn":   "7200",
			"userId":      "1",
		})
	})
	mux.HandleFunc("/sender/messages", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			t.Errorf("没带登录态：%q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Fa-Namespace-Code") != "default" {
			t.Errorf("没带命名空间：%q", r.Header.Get("X-Fa-Namespace-Code"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"id":"1","sendStatus":"sent"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	s := NewSender(srv.URL, srv.URL+"/authentication/credential-auth", "AK", "SK", "feishu", "default")
	msg := Message{
		Title: "发布失败", Level: "error",
		Template:  TemplateFailed,
		Variables: map[string]string{"pipeline": "tprobe", "stage": "验证"},
		Recipient: "研发群",
	}
	if res, err := s.Notify(context.Background(), msg); err != nil {
		t.Fatalf("notify: %v", err)
	} else if res.Status != "sent" || res.RecordID != 1 {
		t.Fatalf("结果不对：%+v", res)
	}
	if _, err := s.Notify(context.Background(), msg); err != nil {
		t.Fatalf("second notify: %v", err)
	}
	if got["templateCode"] != TemplateFailed || got["channel"] != "feishu" {
		t.Fatalf("报文不对：%v", got)
	}
	vars, _ := got["variables"].(map[string]any)
	if vars["pipeline"] != "tprobe" {
		t.Fatalf("变量没带过去：%v", got["variables"])
	}
	if n := atomic.LoadInt32(&tokenCalls); n != 1 {
		t.Fatalf("token 应该复用，实际换了 %d 次", n)
	}
}

// 渠道投递失败要能冒出来（cd 会把它写进发布日志）。
func TestSenderSurfacesChannelFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authentication/credential-auth", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"accessToken":"tok","expiresIn":"600"}`))
	})
	mux.HandleFunc("/sender/messages", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"2","sendStatus":"failed","failReason":"飞书返回 19021"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	s := NewSender(srv.URL, srv.URL+"/authentication/credential-auth", "AK", "SK", "feishu", "default")
	res, err := s.Notify(context.Background(), Message{Template: TemplateSucceeded})
	if err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("应带出失败原因，实际 %v", err)
	}
	if res.Status != "failed" || res.RecordID != 2 || !strings.Contains(res.Error, "19021") {
		t.Fatalf("失败结果应带记录 id 与原因：%+v", res)
	}
}

// Record 查询发送记录：重发是异步入队，要靠它回头确认最终结果。
func TestSenderRecordStatus(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/authentication/credential-auth", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"accessToken":"tok","expiresIn":"600"}`))
	})
	mux.HandleFunc("/sender/records/9", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fa-Namespace-Code") != "default" {
			t.Errorf("没带命名空间：%q", r.Header.Get("X-Fa-Namespace-Code"))
		}
		_, _ = w.Write([]byte(`{"id":"9","sendStatus":"sent","retryCount":0}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	s := NewSender(srv.URL, srv.URL+"/authentication/credential-auth", "AK", "SK", "feishu", "default")
	res, err := s.Record(context.Background(), 9)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if res.Status != "sent" || res.RecordID != 9 || res.Channel != "feishu" {
		t.Fatalf("结果不对：%+v", res)
	}
}

// 凭证错/未配置时不发，但也不能崩。
func TestSenderDisabledIsNoop(t *testing.T) {
	if res, err := NewSender("", "", "", "", "feishu", "").Notify(context.Background(), Message{}); err != nil {
		t.Fatalf("未配置时应跳过：%v", err)
	} else if res.Status != "skipped" {
		t.Fatalf("未配置应标记 skipped：%+v", res)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"message":"bad credential"}`))
	}))
	defer srv.Close()
	s := NewSender(srv.URL, srv.URL+"/authentication/credential-auth", "AK", "SK", "feishu", "default")
	s.now = func() time.Time { return time.Unix(1700000000, 0) }
	if _, err := s.Notify(context.Background(), Message{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("应当把 HTTP 401 带出来，实际 %v", err)
	}
}
