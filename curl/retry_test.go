package curl_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/magic-lib/go-plat-curl/curl"
)

// 第一次请求失败后重试成功：每次都要带完整的请求内容，结果里不能残留上一次的错误
func TestRetryAfterFail(t *testing.T) {
	const okBody = `{"ok":1}`
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		for _, disconnect := range []bool{true, false} {
			name := method + "/业务条件重试"
			if disconnect {
				name = method + "/断开连接"
			}
			t.Run(name, func(t *testing.T) {
				wantBody := ""
				var data any
				if method == http.MethodPost {
					wantBody = `{"a":1}`
					data = map[string]any{"a": 1}
				}
				var count atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					n := count.Add(1)
					if string(body) != wantBody {
						t.Errorf("第 %d 次请求内容 = %q，期望 %q", n, body, wantBody)
					}
					if n > 1 {
						_, _ = w.Write([]byte(okBody))
						return
					}
					if !disconnect {
						w.WriteHeader(http.StatusInternalServerError)
						_, _ = w.Write([]byte("第一次的错误内容"))
						return
					}
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Errorf("断开连接失败: %v", err)
						return
					}
					_ = conn.Close()
				}))
				defer srv.Close()

				resp := curl.NewClient().NewRequest(&curl.Request{Url: srv.URL, Method: method, Data: data}).
					SetRetryPolicy(&curl.RetryPolicy{
						Attempts: 3,
						Delay:    time.Millisecond,
						RetryCondFunc: func(resp *curl.Response) error {
							if resp.StatusCode != http.StatusOK {
								return errors.New("需要重试")
							}
							return nil
						},
					}).Submit(context.Background())

				if resp.Error != nil || resp.StatusCode != http.StatusOK || resp.Response != okBody {
					t.Errorf("状态 = %d，响应 = %q，错误 = %v", resp.StatusCode, resp.Response, resp.Error)
				}
				if count.Load() != 2 {
					t.Errorf("请求次数 = %d，期望 2", count.Load())
				}
			})
		}
	}
}

// 重试全部失败时仍要返回错误
func TestRetryAllFail(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	resp := curl.NewClient().NewRequest(&curl.Request{Url: url, Method: http.MethodPost, Data: map[string]any{"a": 1}}).
		SetRetryPolicy(&curl.RetryPolicy{Attempts: 2, Delay: time.Millisecond}).Submit(context.Background())
	if resp.Error == nil {
		t.Error("全部失败时应返回错误")
	}
}
