package main

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestRunServesHealthzAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	addrc := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(k string) string {
			if k == "HTTP_ADDR" {
				return "127.0.0.1:0"
			}
			return ""
		}, func(a string) { addrc <- a })
	}()
	var addr string
	select {
	case addr = <-addrc:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not start listening")
	}
	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v after cancel, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after cancel")
	}
}

func TestRunRefusesAnUnbindableAddress(t *testing.T) {
	err := run(context.Background(), func(k string) string {
		if k == "HTTP_ADDR" {
			return "256.0.0.1:99999"
		}
		return ""
	}, nil)
	if err == nil {
		t.Fatal("run succeeded on an unbindable address")
	}
}

func TestHealthzRejectsPost(t *testing.T) {
	srv := newMux()
	rec := &statusRecorder{header: http.Header{}}
	req, _ := http.NewRequest(http.MethodPost, "/healthz", nil)
	srv.ServeHTTP(rec, req)
	if rec.code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d, want 405", rec.code)
	}
}

type statusRecorder struct {
	header http.Header
	code   int
}

func (r *statusRecorder) Header() http.Header         { return r.header }
func (r *statusRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *statusRecorder) WriteHeader(c int)           { r.code = c }
