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
	"testing"
	"time"
)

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
		var log bytes.Buffer
		if status, _, err := send(t, shop(t, &log, "", CartAdd).URL, CartAdd, pencil); err != nil || status != 201 {
			t.Errorf("%d, %v", status, err)
		}
	})
	t.Run("app-5xx", func(t *testing.T) {
		var log bytes.Buffer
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
	var log bytes.Buffer
	s := shop(t, &log, "", CartAdd)

	if status, _, err := send(t, front(t, s.URL, "", CartAdd, nil), CartAdd, pencil); err != nil || status != 201 {
		t.Errorf("장애 없음: %d, %v", status, err)
	}
	t.Run("net-5xx", func(t *testing.T) {
		log.Reset()
		if status, _, err := send(t, front(t, s.URL, "net-5xx", CartAdd, nil), CartAdd, pencil); err != nil || status != 502 || log.Len() != 0 {
			t.Errorf("%d, %v, 로그 %s", status, err, &log)
		}
	})
	t.Run("net-drop", func(t *testing.T) {
		log.Reset()
		if _, _, err := send(t, front(t, s.URL, "net-drop", CartAdd, nil), CartAdd, pencil); !errors.Is(err, context.DeadlineExceeded) || log.Len() != 0 {
			t.Errorf("%v, 로그 %s", err, &log)
		}
	})
	// 응답만 늦는 장애에서는 제품이 처리한 기록이 남는다. 제품이 멈춘 app-hang과 다른 점이다.
	t.Run("net-delay", func(t *testing.T) {
		log.Reset()
		if _, _, err := send(t, front(t, s.URL, "net-delay", CartAdd, nil), CartAdd, pencil); !errors.Is(err, context.DeadlineExceeded) || log.Len() == 0 {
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
