package failurecause

import (
	"bytes"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bot-loop/ui-qa/demo"
	"github.com/bot-loop/ui-qa/serverlog"
)

const (
	testIDHeader = "x-test-id"
	// hangTime은 테스트의 제한 시간보다 길다.
	hangTime = 60 * time.Second
	// cacheSize는 제품이 평소에 쓰는 메모리다. pod-limit은 한도를 이보다 낮게 둔다.
	cacheSize = 48 << 20
	// leakSize는 pod-leak이 요청마다 새는 양이다.
	leakSize = 48 << 20
	// raceSpan은 담기 하나를 저장하는 데 걸리는 가장 긴 시간이다. 이 안에 다음 요청이 오면 겹칠 수 있다.
	// fc-pair의 두 담기는 40~70ms 떨어져 있어 절반 남짓 겹친다.
	raceSpan = 120 * time.Millisecond
	// resetRate는 net-reset이 요청 하나를 끊는 확률이다. 브라우저는 쓰던 연결이 끊기면 한 번 다시 보내므로
	// 이어서 두 번 끊겨야 테스트가 실패한다.
	resetRate = 0.6
)

// lockedWriter는 데모와 결함 처리기가 같은 로그에 줄 단위로 쓰게 한다.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// App은 제품 버그 하나가 든 데모 상점이다. defect가 비면 버그가 없는 이전 버전이다.
// exit는 서버가 죽는 버그가 부른다.
func App(log io.Writer, defect string, at Point, status int, exit func(code int)) http.Handler {
	out := &lockedWriter{w: log}
	shop := demo.New(out)
	var mu sync.Mutex
	var last time.Time // 앞 담기 요청을 받은 시각
	var held [][]byte

	answer := func(w http.ResponseWriter, r *http.Request, status int, event, body string) {
		line, err := serverlog.Entry{Time: time.Now(), TestID: r.Header.Get(testIDHeader), Method: r.Method,
			Path: r.URL.Path, Status: status, Event: event}.Line()
		if err == nil {
			_, err = out.Write(line)
		}
		if err != nil {
			http.Error(w, "log", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body) // 브라우저가 먼저 끊은 것은 알릴 곳이 없음
	}
	// 제품은 첫 API 요청에서 캐시를 채운다. 시작할 때 채우면 메모리 한도가 낮은 Pod이 뜨지도 못한다.
	var warm sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			warm.Do(func() {
				mu.Lock()
				held = append(held, filled(cacheSize))
				mu.Unlock()
			})
		}
		here := r.Method == at.Method && r.URL.Path == at.Path
		switch {
		case defect == "pod-leak" && r.URL.Path != "/healthz":
			mu.Lock()
			held = append(held, filled(leakSize))
			mu.Unlock()
		case defect == "app-crash" && here:
			exit(2)
			return
		case defect == "app-hang" && here:
			if err := buffer(r); err != nil || !hold(r) {
				return
			}
		case defect == "app-5xx" && here:
			answer(w, r, status, "server.error", `{"error":"internal"}`)
			return
		case defect == "app-race" && here:
			mu.Lock()
			overlap := time.Since(last) < rand.N(raceSpan)
			last = time.Now()
			mu.Unlock()
			// 앞 요청이 저장하는 동안 읽은 장바구니로 덮어써 뒤에 담은 것이 사라진다.
			if overlap {
				answer(w, r, http.StatusCreated, "cart.item_added", `{"item_id":0,"quantity":1}`)
				return
			}
		case defect == "ui-silent" && r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/"):
			page := &buffered{header: http.Header{}, status: http.StatusOK}
			shop.ServeHTTP(page, r)
			for k, v := range page.header {
				w.Header()[k] = v
			}
			w.WriteHeader(page.status)
			_, _ = w.Write(bytes.Replace(page.body.Bytes(), []byte("<script>"), []byte(silentScript(at)+"<script>"), 1))
			return
		}
		shop.ServeHTTP(w, r)
	})
}

// silentScript는 화면이 at 요청을 보내지 않게 한다.
func silentScript(at Point) string {
	return `<script>const send = window.fetch; window.fetch = (path, options) =>
  path === '` + at.Path + `' && (options?.method ?? 'GET') === '` + at.Method + `' ? new Promise(() => {}) : send(path, options);</script>
`
}

type buffered struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *buffered) Header() http.Header         { return b.header }
func (b *buffered) WriteHeader(status int)      { b.status = status }
func (b *buffered) Write(p []byte) (int, error) { return b.body.Write(p) }

// filled는 실제로 메모리를 차지하도록 모든 쪽에 쓴다.
func filled(size int) []byte {
	b := make([]byte, size)
	for i := 0; i < size; i += os.Getpagesize() {
		b[i] = 1
	}
	return b
}
