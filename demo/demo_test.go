package demo

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/serverlog"
)

func do(h http.Handler, testID, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if testID != "" {
		req.Header.Set("x-test-id", testID)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func entries(t *testing.T, log string) []serverlog.Entry {
	t.Helper()
	var out []serverlog.Entry
	for _, line := range strings.SplitAfter(log, "\n") {
		if line == "" {
			continue
		}
		var e serverlog.Entry
		if !strings.HasSuffix(line, "\n") || json.Unmarshal([]byte(line), &e) != nil {
			t.Fatalf("온전하지 않은 로그 줄: %q", line)
		}
		out = append(out, e)
	}
	return out
}

func TestResponses(t *testing.T) {
	const add = `{"item_id":1,"quantity":2}`
	tooLarge := `{"item_id":1,"quantity":2}` + strings.Repeat(" ", 4096)
	tests := []struct {
		name         string
		before       []string // 먼저 담을 본문
		method, path string
		body         string
		status       int
		want         string // JSON 본문 전체. HTML은 포함해야 하는 문자열
		event        string
	}{
		{"index", nil, "GET", "/", "", 200, "<title>데모 상점</title>", "page.viewed"},
		{"cart page", nil, "GET", "/cart", "", 200, `<a href="/checkout">주문하기</a>`, "page.viewed"},
		{"checkout page", nil, "GET", "/checkout", "", 200, "주문 제출", "page.viewed"},
		{"healthz", nil, "GET", "/healthz", "", 200, `{"status":"ok"}`, "health.checked"},
		{"items", nil, "GET", "/api/items", "", 200,
			`{"items":[{"id":1,"name":"연필","price":1200},{"id":2,"name":"공책","price":3500},{"id":3,"name":"지우개","price":700}]}`, "items.listed"},
		{"empty cart", nil, "GET", "/api/cart", "", 200, `{"lines":[],"total":0}`, "cart.viewed"},
		{"cart", []string{add}, "GET", "/api/cart", "", 200,
			`{"lines":[{"item_id":1,"name":"연필","quantity":2,"amount":2400}],"total":2400}`, "cart.viewed"},
		{"add", nil, "POST", "/api/cart", add, 201, add, "cart.item_added"},
		{"unknown item", nil, "POST", "/api/cart", `{"item_id":9,"quantity":1}`, 422, `{"error":"invalid_item"}`, "cart.item_rejected"},
		{"zero quantity", nil, "POST", "/api/cart", `{"item_id":1,"quantity":0}`, 422, `{"error":"invalid_item"}`, "cart.item_rejected"},
		{"huge quantity", nil, "POST", "/api/cart", `{"item_id":1,"quantity":1001}`, 422, `{"error":"invalid_item"}`, "cart.item_rejected"},
		{"order", []string{add}, "POST", "/api/orders", `{"recipient":"가상 고객"}`, 201, `{"order_id":"order-1"}`, "order.submitted"},
		{"order empty cart", nil, "POST", "/api/orders", `{"recipient":"가상 고객"}`, 422, `{"error":"invalid_order"}`, "order.rejected"},
		{"order blank name", []string{add}, "POST", "/api/orders", `{"recipient":"  "}`, 422, `{"error":"invalid_order"}`, "order.rejected"},
		{"broken json", nil, "POST", "/api/cart", `{"item_id":`, 400, `{"error":"invalid_json"}`, "request.invalid"},
		{"broken order json", nil, "POST", "/api/orders", `x`, 400, `{"error":"invalid_json"}`, "request.invalid"},
		{"trailing data", nil, "POST", "/api/cart", add + add, 400, `{"error":"invalid_json"}`, "request.invalid"},
		{"over 4KiB", nil, "POST", "/api/cart", tooLarge, 400, `{"error":"invalid_json"}`, "request.invalid"},
		{"not found", nil, "GET", "/nope", "", 404, `{"error":"not_found"}`, "request.not_found"},
		{"method not allowed", nil, "DELETE", "/api/cart", "", 405, `{"error":"method_not_allowed"}`, "request.method_not_allowed"},
		{"head", nil, "HEAD", "/", "", 405, `{"error":"method_not_allowed"}`, "request.method_not_allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			h := New(&log)
			for _, b := range tt.before {
				do(h, "", "POST", "/api/cart", b)
			}
			log.Reset()
			rec := do(h, "", tt.method, tt.path, tt.body)
			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			got := rec.Body.String()
			if strings.HasPrefix(tt.want, "{") {
				if got != tt.want {
					t.Errorf("body = %s, want %s", got, tt.want)
				}
			} else if !strings.Contains(got, tt.want) {
				t.Errorf("body에 %q 없음", tt.want)
			}
			es := entries(t, log.String())
			if len(es) != 1 {
				t.Fatalf("로그 %d줄, want 1", len(es))
			}
			e := es[0]
			if e.Method != tt.method || e.Path != tt.path || e.Status != tt.status || e.Event != tt.event {
				t.Errorf("log = %+v", e)
			}
		})
	}
}

func TestAllowHeader(t *testing.T) {
	rec := do(New(io.Discard), "", "PUT", "/api/cart", "")
	if got := rec.Header().Get("Allow"); got != "GET, POST" {
		t.Errorf("Allow = %q", got)
	}
}

func TestOrderEmptiesCartAndNumbersPerTestID(t *testing.T) {
	h := New(io.Discard)
	for _, want := range []string{"order-1", "order-2"} {
		do(h, "a", "POST", "/api/cart", `{"item_id":2,"quantity":1}`)
		rec := do(h, "a", "POST", "/api/orders", `{"recipient":"가상 고객"}`)
		if got := rec.Body.String(); got != `{"order_id":"`+want+`"}` {
			t.Errorf("body = %s, want %s", got, want)
		}
		if got := do(h, "a", "GET", "/api/cart", "").Body.String(); got != `{"lines":[],"total":0}` {
			t.Errorf("주문 뒤 장바구니 = %s", got)
		}
	}
}

func TestCartIsolatedByTestID(t *testing.T) {
	h := New(io.Discard)
	do(h, "run.a.0", "POST", "/api/cart", `{"item_id":1,"quantity":1}`)
	if got := do(h, "run.b.0", "GET", "/api/cart", "").Body.String(); got != `{"lines":[],"total":0}` {
		t.Errorf("다른 test_id의 장바구니 = %s", got)
	}
	if rec := do(h, "run.b.0", "POST", "/api/orders", `{"recipient":"가상 고객"}`); rec.Code != 422 {
		t.Errorf("다른 test_id의 주문 status = %d, want 422", rec.Code)
	}
}

func TestLogFormat(t *testing.T) {
	var log bytes.Buffer
	do(New(&log), "run.tc.0", "GET", "/healthz", "")
	var m map[string]any
	if err := json.Unmarshal(log.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 6 {
		t.Errorf("필드 %d개, want 6: %v", len(m), m)
	}
	for k, want := range map[string]any{"test_id": "run.tc.0", "method": "GET", "path": "/healthz", "status": float64(200), "event": "health.checked"} {
		if m[k] != want {
			t.Errorf("%s = %#v, want %#v", k, m[k], want)
		}
	}
	s, _ := m["time"].(string)
	if _, err := time.Parse(time.RFC3339, s); err != nil || !strings.HasSuffix(s, "Z") {
		t.Errorf("time = %q: UTC RFC 3339가 아님", s)
	}
}

func TestLogOmitsQueryAndRecipient(t *testing.T) {
	var log bytes.Buffer
	h := New(&log)
	do(h, "", "POST", "/api/cart?token=query-secret", `{"item_id":1,"quantity":1}`)
	rec := do(h, "", "POST", "/api/orders?token=query-secret", `{"recipient":"name-secret"}`)
	if rec.Code != 201 {
		t.Fatalf("status = %d", rec.Code)
	}
	for _, s := range []string{"query-secret", "name-secret"} {
		if strings.Contains(log.String(), s) || strings.Contains(rec.Body.String(), s) {
			t.Errorf("%q가 로그나 응답에 있음: %s", s, log.String())
		}
	}
}

// spyWriter는 응답이 나가기 시작했는지 기록한다.
type spyWriter struct {
	*httptest.ResponseRecorder
	sent bool
}

func (w *spyWriter) WriteHeader(code int) {
	w.sent = true
	w.ResponseRecorder.WriteHeader(code)
}

func (w *spyWriter) Write(p []byte) (int, error) {
	w.sent = true
	return w.ResponseRecorder.Write(p)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestLogWrittenBeforeResponse(t *testing.T) {
	rw := &spyWriter{ResponseRecorder: httptest.NewRecorder()}
	writes := 0
	h := New(writerFunc(func(p []byte) (int, error) {
		writes++
		if rw.sent {
			t.Error("로그를 쓰기 전에 응답이 나감")
		}
		return len(p), nil
	}))
	h.ServeHTTP(rw, httptest.NewRequest("GET", "/healthz", nil))
	if writes != 1 || !rw.sent {
		t.Errorf("writes = %d, sent = %v", writes, rw.sent)
	}
}

func TestLogFailureReturns500(t *testing.T) {
	h := New(writerFunc(func([]byte) (int, error) { return 0, errors.New("disk full") }))
	rec := do(h, "", "GET", "/", "")
	if rec.Code != 500 || rec.Body.String() != `{"error":"log_unavailable"}` {
		t.Errorf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestPanicReturns500AndLogs(t *testing.T) {
	var log bytes.Buffer
	h := logged(&log, func(*http.Request) response { panic("boom") })
	rec := do(h, "", "GET", "/", "")
	if rec.Code != 500 || rec.Body.String() != `{"error":"internal"}` {
		t.Errorf("status = %d, body = %s", rec.Code, rec.Body)
	}
	es := entries(t, log.String())
	if len(es) != 1 || es[0].Status != 500 || es[0].Event != "server.error" {
		t.Errorf("log = %+v", es)
	}
}

// TestConcurrentRequestsLogWholeLines는 -race로 돌려야 로그 쓰기의 동시 접근을 잡는다.
func TestConcurrentRequestsLogWholeLines(t *testing.T) {
	var log bytes.Buffer
	h := New(&log)
	const n = 50
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() { do(h, "run.tc.0", "POST", "/api/cart", `{"item_id":1,"quantity":1}`) })
	}
	wg.Wait()
	es := entries(t, log.String())
	if len(es) != n || slices.ContainsFunc(es, func(e serverlog.Entry) bool { return e.Status != 201 }) {
		t.Errorf("로그 %d줄: %+v", len(es), es)
	}
	if got := do(h, "run.tc.0", "GET", "/api/cart", "").Body.String(); !strings.Contains(got, `"quantity":50`) {
		t.Errorf("cart = %s", got)
	}
}

func TestCheckAddr(t *testing.T) {
	for name, tt := range map[string]struct {
		addr string
		ok   bool
	}{
		"loopback":       {"127.0.0.1:20930", true},
		"port zero":      {"127.0.0.1:0", true},
		"all_interfaces": {"0.0.0.0:20930", false},
		"localhost":      {"localhost:20930", false},
		"empty_host":     {":20930", false},
		"ipv6":           {"[::1]:20930", false},
		"no port":        {"127.0.0.1", false},
		"empty port":     {"127.0.0.1:", false},
		"named port":     {"127.0.0.1:http", false},
		"port range":     {"127.0.0.1:65536", false},
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckAddr(tt.addr); (err == nil) != tt.ok {
				t.Errorf("CheckAddr(%q) = %v", tt.addr, err)
			}
		})
	}
}

// Routes의 모든 항목이 처리기에 있고, 경로마다 처리기가 받는 메서드와 같은지 확인한다.
func TestRoutesMatchHandler(t *testing.T) {
	h := New(io.Discard)
	methods := map[string][]string{}
	for _, r := range Routes() {
		methods[r.Path] = append(methods[r.Path], r.Method)
		if code := do(h, "", r.Method, r.Path, "").Code; code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
			t.Errorf("%s %s: %d", r.Method, r.Path, code)
		}
	}
	if len(methods) != 7 {
		t.Errorf("경로 %d개", len(methods))
	}
	for path, want := range methods {
		if got := do(h, "", http.MethodOptions, path, "").Header().Get("Allow"); got != strings.Join(want, ", ") {
			t.Errorf("%s: 처리기 %q, Routes %q", path, got, want)
		}
	}
}

func TestPages(t *testing.T) {
	pages, err := Pages()
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 3 {
		t.Errorf("화면 %d개", len(pages))
	}
	for path, want := range pages {
		if got := do(New(io.Discard), "", http.MethodGet, path, "").Body.Bytes(); !bytes.Equal(got, want) {
			t.Errorf("%s: 처리기의 HTML과 다름", path)
		}
	}
}
