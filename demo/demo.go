// Package demo는 화면 QA 대상인 데모 상점이다. 데이터는 모두 합성이다.
package demo

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	testIDHeader = "x-test-id"
	maxBody      = 4 << 10
	// maxQuantity는 한 번에 담는 수량의 상한이다. 합계가 정수 범위를 넘지 않게 한다.
	maxQuantity = 1000
)

//go:embed static/*.html
var static embed.FS

type item struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Price int    `json:"price"`
}

var items = []item{{1, "연필", 1200}, {2, "공책", 3500}, {3, "지우개", 700}}

type cartLine struct {
	ItemID   int    `json:"item_id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Amount   int    `json:"amount"`
}

// session은 x-test-id 값 하나의 장바구니와 주문 번호다.
type session struct {
	quantity map[int]int // 상품 id별 수량
	orders   int
}

type shop struct {
	mu       sync.Mutex
	sessions map[string]*session
}

// Route는 데모 상점이 받는 메서드와 경로다.
type Route struct{ Method, Path string }

// pageFiles는 화면 경로와 static/의 파일 이름이다.
var pageFiles = map[string]string{"/": "index.html", "/cart": "cart.html", "/checkout": "checkout.html"}

// handlers는 경로와 메서드별 처리기 표다.
func (s *shop) handlers() map[string]map[string]func(*http.Request) response {
	routes := map[string]map[string]func(*http.Request) response{
		"/healthz":    {http.MethodGet: health},
		"/api/items":  {http.MethodGet: listItems},
		"/api/cart":   {http.MethodGet: s.viewCart, http.MethodPost: s.addToCart},
		"/api/orders": {http.MethodPost: s.submitOrder},
	}
	for path, name := range pageFiles {
		routes[path] = map[string]func(*http.Request) response{http.MethodGet: page(name)}
	}
	return routes
}

// Routes는 New가 쓰는 표에서 만든 목록이다. 경로와 메서드 순이다.
func Routes() []Route {
	var out []Route
	table := (&shop{}).handlers()
	for _, path := range slices.Sorted(maps.Keys(table)) {
		for _, method := range slices.Sorted(maps.Keys(table[path])) {
			out = append(out, Route{method, path})
		}
	}
	return out
}

// Pages는 화면 경로별 HTML이다.
func Pages() (map[string][]byte, error) {
	out := map[string][]byte{}
	for path, name := range pageFiles {
		body, err := static.ReadFile("static/" + name)
		if err != nil {
			return nil, err
		}
		out[path] = body
	}
	return out, nil
}

// New는 요청마다 log에 JSON 한 줄을 쓰는 데모 상점 처리기를 만든다.
func New(log io.Writer) http.Handler {
	s := &shop{sessions: map[string]*session{}}
	routes := s.handlers()
	return logged(log, func(r *http.Request) response {
		methods, ok := routes[r.URL.Path]
		if !ok {
			return errorResponse(http.StatusNotFound, "request.not_found", "not_found")
		}
		handle, ok := methods[r.Method]
		if !ok {
			res := errorResponse(http.StatusMethodNotAllowed, "request.method_not_allowed", "method_not_allowed")
			res.allow = strings.Join(slices.Sorted(maps.Keys(methods)), ", ")
			return res
		}
		return handle(r)
	})
}

// CheckAddr는 addr의 호스트가 127.0.0.1이고 포트가 있는지 확인한다.
func CheckAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("주소 %q: %w", addr, err)
	}
	if host != "127.0.0.1" {
		return fmt.Errorf("주소 %q: 호스트는 127.0.0.1만 받음", addr)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("주소 %q: 포트는 0~65535의 숫자", addr)
	}
	return nil
}

func page(name string) func(*http.Request) response {
	return func(*http.Request) response {
		body, err := static.ReadFile("static/" + name)
		if err != nil {
			panic(err) // 빌드에 넣은 파일이 없는 것은 코드 오류
		}
		return response{status: http.StatusOK, event: "page.viewed", contentType: "text/html; charset=utf-8", body: body}
	}
}

func health(*http.Request) response {
	return jsonResponse(http.StatusOK, "health.checked", map[string]string{"status": "ok"})
}

func listItems(*http.Request) response {
	return jsonResponse(http.StatusOK, "items.listed", map[string]any{"items": items})
}

func (s *shop) viewCart(r *http.Request) response {
	s.mu.Lock()
	defer s.mu.Unlock()
	quantity := s.session(r).quantity
	lines := []cartLine{}
	total := 0
	for _, it := range items {
		if n := quantity[it.ID]; n > 0 {
			lines = append(lines, cartLine{it.ID, it.Name, n, n * it.Price})
			total += n * it.Price
		}
	}
	return jsonResponse(http.StatusOK, "cart.viewed", map[string]any{"lines": lines, "total": total})
}

func (s *shop) addToCart(r *http.Request) response {
	var req struct {
		ItemID   int `json:"item_id"`
		Quantity int `json:"quantity"`
	}
	if err := decode(r, &req); err != nil {
		return invalidJSON()
	}
	known := slices.ContainsFunc(items, func(it item) bool { return it.ID == req.ItemID })
	if !known || req.Quantity < 1 || req.Quantity > maxQuantity {
		return errorResponse(http.StatusUnprocessableEntity, "cart.item_rejected", "invalid_item")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session(r).quantity[req.ItemID] += req.Quantity
	return jsonResponse(http.StatusCreated, "cart.item_added", req)
}

// submitOrder는 받는 사람 이름을 확인만 하고 저장하거나 돌려주지 않는다.
func (s *shop) submitOrder(r *http.Request) response {
	var req struct {
		Recipient string `json:"recipient"`
	}
	if err := decode(r, &req); err != nil {
		return invalidJSON()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	se := s.session(r)
	if strings.TrimSpace(req.Recipient) == "" || len(se.quantity) == 0 {
		return errorResponse(http.StatusUnprocessableEntity, "order.rejected", "invalid_order")
	}
	se.orders++
	clear(se.quantity)
	return jsonResponse(http.StatusCreated, "order.submitted", map[string]string{"order_id": "order-" + strconv.Itoa(se.orders)})
}

// session은 s.mu를 잡은 상태에서 부른다.
func (s *shop) session(r *http.Request) *session {
	id := r.Header.Get(testIDHeader)
	se, ok := s.sessions[id]
	if !ok {
		se = &session{quantity: map[int]int{}}
		s.sessions[id] = se
	}
	return se
}

// decode는 maxBody 이하인 JSON 값 하나를 읽는다.
func decode(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(body) > maxBody {
		return errors.New("본문이 4KiB를 넘음")
	}
	return json.Unmarshal(body, v)
}

func invalidJSON() response {
	return errorResponse(http.StatusBadRequest, "request.invalid", "invalid_json")
}

func errorResponse(status int, event, code string) response {
	return jsonResponse(status, event, map[string]string{"error": code})
}

func jsonResponse(status int, event string, v any) response {
	body, err := json.Marshal(v)
	if err != nil {
		panic(err) // 문자열과 정수만 담으므로 실패하면 코드 오류
	}
	return response{status: status, event: event, contentType: "application/json", body: body}
}
