package failurecause

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer는 서버가 쓰는 동안 테스트가 읽어도 되는 로그다.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (s *syncBuffer) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.Reset()
}

func shop(t *testing.T, log io.Writer, defect string, at Point) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(App(log, defect, at, 503, func(int) { panic(http.ErrAbortHandler) }))
	t.Cleanup(s.Close)
	return s
}

func send(t *testing.T, base string, p Point, body string) (int, string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, p.Method, base+p.Path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(testIDHeader, "t1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	return res.StatusCode, string(data), err
}

const pencil = `{"item_id":1,"quantity":1}`

func TestAppDefects(t *testing.T) {
	t.Run("none", func(t *testing.T) {
		var log syncBuffer
		if status, _, err := send(t, shop(t, &log, "", CartAdd).URL, CartAdd, pencil); err != nil || status != 201 {
			t.Errorf("%d, %v", status, err)
		}
	})
	t.Run("app-5xx", func(t *testing.T) {
		var log syncBuffer
		s := shop(t, &log, "app-5xx", CartAdd)
		if status, _, err := send(t, s.URL, CartAdd, pencil); err != nil || status != 503 || !strings.Contains(log.String(), `"status":503`) {
			t.Errorf("%d, %v, 로그 %s", status, err, &log)
		}
		if status, _, err := send(t, s.URL, CartView, ""); err != nil || status != 200 {
			t.Errorf("다른 요청: %d, %v", status, err)
		}
	})
	t.Run("app-hang", func(t *testing.T) {
		if _, _, err := send(t, shop(t, io.Discard, "app-hang", CartView).URL, CartView, ""); !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
	})
	// 테스트가 끊으면 본문이 있는 요청도 바로 놓는다. 놓지 않으면 서버를 닫는 데 hangTime이 걸린다.
	t.Run("app-hang_body", func(t *testing.T) {
		start := time.Now()
		s := httptest.NewServer(App(io.Discard, "app-hang", CartAdd, 503, nil))
		if _, _, err := send(t, s.URL, CartAdd, pencil); !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
		s.Close()
		if took := time.Since(start); took > hangTime/2 {
			t.Errorf("서버를 닫는 데 %s", took)
		}
	})
	t.Run("app-crash", func(t *testing.T) {
		if _, _, err := send(t, shop(t, io.Discard, "app-crash", CartView).URL, CartView, ""); err == nil {
			t.Error("응답이 나옴")
		}
	})
	t.Run("ui-silent", func(t *testing.T) {
		s := shop(t, io.Discard, "ui-silent", Order)
		if _, page, err := send(t, s.URL, Point{"GET", "/checkout"}, ""); err != nil || !strings.Contains(page, "path === '/api/orders'") {
			t.Errorf("%v\n%s", err, page)
		}
	})
}

func front(t *testing.T, target, fault string, at Point, kill func()) string {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(Front(u, fault, at, 502, kill))
	t.Cleanup(s.Close)
	return s.URL
}

func TestFrontFaults(t *testing.T) {
	var log syncBuffer
	s := shop(t, &log, "", CartAdd)

	if status, _, err := send(t, front(t, s.URL, "", CartAdd, nil), CartAdd, pencil); err != nil || status != 201 {
		t.Errorf("장애 없음: %d, %v", status, err)
	}
	t.Run("net-5xx", func(t *testing.T) {
		log.Reset()
		if status, _, err := send(t, front(t, s.URL, "net-5xx", CartAdd, nil), CartAdd, pencil); err != nil || status != 502 || log.String() != "" {
			t.Errorf("%d, %v, 로그 %s", status, err, &log)
		}
	})
	t.Run("net-drop", func(t *testing.T) {
		log.Reset()
		if _, _, err := send(t, front(t, s.URL, "net-drop", CartAdd, nil), CartAdd, pencil); !errors.Is(err, context.DeadlineExceeded) || log.String() != "" {
			t.Errorf("%v, 로그 %s", err, &log)
		}
	})
	// 본문이 있는 요청도 끊으면 바로 놓는다. 놓지 않으면 서버를 닫는 데 hangTime이 걸린다.
	t.Run("net-drop_release", func(t *testing.T) {
		u, err := url.Parse(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		dropping := httptest.NewServer(Front(u, "net-drop", CartAdd, 502, nil))
		if _, _, err := send(t, dropping.URL, CartAdd, pencil); !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
		dropping.Close()
		if took := time.Since(start); took > hangTime/2 {
			t.Errorf("서버를 닫는 데 %s", took)
		}
	})
	// 응답만 늦는 장애에서는 제품이 처리한 기록이 남는다. 제품이 멈춘 app-hang과 다른 점이다.
	t.Run("net-delay", func(t *testing.T) {
		log.Reset()
		if _, _, err := send(t, front(t, s.URL, "net-delay", CartAdd, nil), CartAdd, pencil); !errors.Is(err, context.DeadlineExceeded) || log.String() == "" {
			t.Errorf("%v, 로그 %s", err, &log)
		}
	})
	t.Run("app-killed", func(t *testing.T) {
		killed := false
		_, _, _ = send(t, front(t, s.URL, "app-killed", CartAdd, func() { killed = true }), CartAdd, pencil)
		if !killed {
			t.Error("제품을 끝내지 않음")
		}
	})
	t.Run("other_request", func(t *testing.T) {
		if status, _, err := send(t, front(t, s.URL, "net-5xx", Order, nil), CartView, ""); err != nil || status != 200 {
			t.Errorf("%d, %v", status, err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		if status, _, err := send(t, front(t, "http://127.0.0.1:1", "", CartAdd, nil), CartAdd, pencil); err == nil {
			t.Errorf("제품에 닿지 못했는데 응답 %d", status)
		}
	})
}
