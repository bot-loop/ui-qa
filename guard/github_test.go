package guard

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func serve(t *testing.T, token string, handler http.HandlerFunc) (*Client, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := NewClient(server.URL+"/", "o/r", token)
	if err != nil {
		t.Fatal(err)
	}
	return c, server.URL
}

func TestLabelEventsFollowsPages(t *testing.T) {
	var self string
	c, url := serve(t, "token", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token" {
			t.Errorf("Authorization=%q", got)
		}
		event := "labeled"
		if r.URL.Query().Get("page") == "2" {
			event = "unlabeled"
		} else {
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?page=2>; rel="next", <%s>; rel="last"`, self, r.URL.Path, self))
		}
		_, _ = fmt.Fprintf(w, `[{"event":%q,"label":{"name":%q}},{"event":"closed"}]`, event, ApprovalLabel)
	})
	self = url
	got, err := c.LabelEvents(t.Context(), 7, ApprovalLabel)
	if err != nil || len(got) != 2 || !got[0].Added || got[1].Added {
		t.Errorf("events=%+v err=%v", got, err)
	}
}

func TestLabelEventsPageError(t *testing.T) {
	var self string
	c, url := serve(t, "token", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s%s?page=2>; rel="next"`, self, r.URL.Path))
		_, _ = io.WriteString(w, `[]`)
	})
	self = url
	if _, err := c.LabelEvents(t.Context(), 7, ApprovalLabel); err == nil {
		t.Error("둘째 페이지 실패가 오류가 아님")
	}
}

func TestNextPageOutsideAPI(t *testing.T) {
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("API 주소 밖으로 요청함")
		_, _ = io.WriteString(w, `[]`)
	}))
	t.Cleanup(outside.Close)
	c, _ := serve(t, "token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Link", "<"+outside.URL+`/next>; rel="next"`)
		_, _ = io.WriteString(w, `[]`)
	})
	if _, err := c.LabelEvents(t.Context(), 7, ApprovalLabel); err == nil {
		t.Error("API 주소 밖의 다음 페이지가 오류가 아님")
	}
}

// 앞선 push 사용자는 뒤 페이지에 있을 수 있다.
func TestPushesFollowsPages(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadGateway} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var self string
			c, url := serve(t, "token", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("after") == "x" {
					w.WriteHeader(status)
					_, _ = io.WriteString(w, `[{"after":"1","actor":{"login":"first"}}]`)
					return
				}
				if q := r.URL.Query(); q.Get("ref") != "refs/heads/feat/x" || q.Get("direction") != "desc" {
					t.Errorf("activity 조회 %q", r.URL.RawQuery)
				}
				w.Header().Set("Link", fmt.Sprintf(`<%s%s?after=x>; rel="next"`, self, r.URL.Path))
				_, _ = io.WriteString(w, `[{"after":"2","actor":{"login":"second"}}]`)
			})
			self = url
			got, err := c.Pushes(t.Context(), "fork/r", "feat/x")
			if status != http.StatusOK {
				if err == nil {
					t.Error("둘째 페이지 실패가 오류가 아님")
				}
				return
			}
			want := []Push{{SHA: "2", Actor: "second"}, {SHA: "1", Actor: "first"}}
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("pushes=%+v err=%v", got, err)
			}
		})
	}
}

func TestResponseLimitAndShape(t *testing.T) {
	for name, body := range map[string]string{
		// 공백을 채워도 JSON은 맞으므로 상한 검사만 걸린다.
		"too_large": "[]" + strings.Repeat(" ", maxResponse),
		"truncated": `[{"event":"labeled"`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
				if _, ok := r.Header["Authorization"]; ok {
					t.Error("토큰이 없는데 Authorization을 보냄")
				}
				_, _ = io.WriteString(w, body)
			})
			if _, err := c.LabelEvents(t.Context(), 7, ApprovalLabel); err == nil {
				t.Error("오류가 아님")
			}
		})
	}
}

func TestNewClientRejectsURL(t *testing.T) {
	for _, bad := range []string{"", "api.example.invalid", "://x"} {
		if _, err := NewClient(bad, "o/r", ""); err == nil {
			t.Errorf("%q가 오류가 아님", bad)
		}
	}
}
