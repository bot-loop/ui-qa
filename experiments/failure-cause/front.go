package failurecause

import (
	"bytes"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// Front는 브라우저와 제품 사이에서 인프라 장애 하나를 낸다. fault가 비면 그대로 넘긴다.
// kill은 제품 프로세스를 밖에서 끝낸다. /healthz는 직접 답해 제품이 뜨지 못한 실행도 테스트까지 간다.
func Front(target *url.URL, fault string, at Point, status int, kill func()) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{DisableKeepAlives: true, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}
	// 제품에 닿지 못하면 게이트웨이의 502를 만들지 않고 연결을 끊는다. 502는 net-5xx의 증상이다.
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { reset(w) }
	if fault == "net-delay" {
		// 제품은 바로 처리하고 로그도 남기지만 응답이 늦게 도착한다.
		proxy.ModifyResponse = func(res *http.Response) error {
			if res.Request.Method == at.Method && res.Request.URL.Path == at.Path {
				hold(res.Request)
			}
			return nil
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = io.WriteString(w, "ok") // 확인하는 쪽이 끊은 것은 알릴 곳이 없음
			return
		}
		if r.Method == at.Method && r.URL.Path == at.Path {
			switch fault {
			case "app-killed":
				kill()
			case "net-reset":
				if rand.Float64() < resetRate {
					reset(w)
					return
				}
			case "net-5xx":
				http.Error(w, http.StatusText(status), status)
				return
			case "net-drop":
				if err := buffer(r); err == nil {
					hold(r)
				}
				return
			}
		}
		proxy.ServeHTTP(w, r)
	})
}

// buffer는 본문을 미리 읽어 둔다. net/http는 본문을 끝까지 읽은 뒤에야 끊긴 연결을 Context로 알린다.
func buffer(r *http.Request) error {
	body, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	return err
}

// hold는 테스트가 포기할 때까지 기다린다. hangTime이 지나도록 기다리고 있으면 true다.
func hold(r *http.Request) bool {
	select {
	case <-r.Context().Done():
		return false
	case <-time.After(hangTime):
		return true
	}
}

// reset은 응답 없이 연결을 끊는다.
func reset(w http.ResponseWriter) {
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetLinger(0) // FIN 대신 RST를 보낸다. 실패해도 연결은 닫힌다
	}
	_ = conn.Close()
}
