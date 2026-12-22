package demo

import (
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/bot-loop/ui-qa/serverlog"
)

// response는 처리기가 메모리에 만든 응답이다. 로그 한 줄을 쓴 뒤에 보낸다.
type response struct {
	status      int
	event       string
	contentType string
	body        []byte
	allow       string // 405의 Allow 헤더
}

// logged는 next의 응답을 로그에 남긴 다음 보낸다.
// 브라우저가 응답을 봤으면 그 줄이 로그에 있다.
func logged(w io.Writer, next func(*http.Request) response) http.Handler {
	var mu sync.Mutex
	writeLine := func(e serverlog.Entry) error {
		line, err := e.Line()
		if err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		_, err = w.Write(line)
		return err
	}
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		res := recovered(next, r)
		err := writeLine(serverlog.Entry{
			Time:   time.Now(),
			TestID: r.Header.Get(testIDHeader),
			Method: r.Method,
			Path:   r.URL.Path,
			Status: res.status,
			Event:  res.event,
		})
		if err != nil {
			log.Printf("demo: 서버 로그 쓰기 실패: %v", err)
			res = errorResponse(http.StatusInternalServerError, "", "log_unavailable")
		}
		if res.allow != "" {
			rw.Header().Set("Allow", res.allow)
		}
		rw.Header().Set("Content-Type", res.contentType)
		rw.WriteHeader(res.status)
		if _, err := rw.Write(res.body); err != nil {
			log.Printf("demo: 응답 전송 실패: %v", err)
		}
	})
}

func recovered(next func(*http.Request) response, r *http.Request) (res response) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("demo: 처리기 panic: %v", p)
			res = errorResponse(http.StatusInternalServerError, "server.error", "internal")
		}
	}()
	return next(r)
}
