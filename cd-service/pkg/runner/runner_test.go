package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifyRetriesUntilHealthy(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	r := NewWSLCRunner("wslc", ".", time.Minute)
	if err := r.Verify(context.Background(), VerifySpec{URL: srv.URL, Timeout: 5 * time.Second}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got < 3 {
		t.Fatalf("calls=%d", got)
	}
}

func TestVerifyReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	r := NewWSLCRunner("wslc", ".", time.Minute)
	err := r.Verify(context.Background(), VerifySpec{URL: srv.URL, Timeout: 2 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("want 500 error, got %v", err)
	}
}

func TestTruncateKeepsLimit(t *testing.T) {
	long := strings.Repeat("x", maxStageLogBytes+100)
	out := truncate(long)
	if len(out) > maxStageLogBytes+64 {
		t.Fatalf("truncated length=%d", len(out))
	}
	if !strings.Contains(out, "已截断") {
		t.Fatalf("missing truncate marker")
	}
}
