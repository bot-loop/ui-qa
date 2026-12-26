// Package failurecause는 일부러 넣은 결함의 실패를 규칙과 LLM이 어떤 원인으로 판정하는지 잰다.
// 설계와 실행 방법은 같은 폴더의 README.md.
package failurecause

import (
	"encoding/hex"
	"math/rand/v2"
	"slices"

	"github.com/bot-loop/ui-qa/triage"
)

// Point는 결함이 나타나는 요청이다.
type Point struct{ Method, Path string }

// 결함을 넣는 요청.
var (
	CartAdd  = Point{"POST", "/api/cart"}
	CartView = Point{"GET", "/api/cart"}
	Order    = Point{"POST", "/api/orders"}
)

// Fault는 결함의 종류다. 증상이 같은 제품 버그와 인프라 장애가 짝을 이룬다.
type Fault struct {
	ID      string
	Symptom string
	Cause   triage.Cause // Product나 Environment
	Kind    bool         // 로컬 쿠버네티스에서만 만들 수 있음
	Holdout bool         // 규칙과 프롬프트를 고칠 때 보지 않고 마지막에 한 번만 잼
}

// Faults는 이슈 #63의 표다.
var Faults = []Fault{
	{ID: "app-crash", Symptom: "refused", Cause: triage.Product},
	{ID: "app-killed", Symptom: "refused", Cause: triage.Environment},
	{ID: "app-hang", Symptom: "timeout", Cause: triage.Product},
	{ID: "net-delay", Symptom: "timeout", Cause: triage.Environment},
	{ID: "app-race", Symptom: "intermittent", Cause: triage.Product},
	{ID: "net-reset", Symptom: "intermittent", Cause: triage.Environment},
	{ID: "app-5xx", Symptom: "5xx", Cause: triage.Product, Holdout: true},
	{ID: "net-5xx", Symptom: "5xx", Cause: triage.Environment, Holdout: true},
	{ID: "ui-silent", Symptom: "missing", Cause: triage.Product},
	{ID: "net-drop", Symptom: "missing", Cause: triage.Environment},
	{ID: "pod-leak", Symptom: "pod_dies", Cause: triage.Product, Kind: true},
	{ID: "pod-limit", Symptom: "pod_dies", Cause: triage.Environment, Kind: true},
	{ID: "pod-config", Symptom: "pod_not_ready", Cause: triage.Product, Kind: true, Holdout: true},
	{ID: "pod-image", Symptom: "pod_not_ready", Cause: triage.Environment, Kind: true, Holdout: true},
	{ID: "pod-resources", Symptom: "pod_not_ready", Cause: triage.Environment, Kind: true, Holdout: true},
}

// FaultByID는 모르는 id면 false다.
func FaultByID(id string) (Fault, bool) {
	i := slices.IndexFunc(Faults, func(f Fault) bool { return f.ID == id })
	if i < 0 {
		return Fault{}, false
	}
	return Faults[i], true
}

// Case는 결함을 넣은 실행 하나의 계획이자 정답이다. 판정 입력과 다른 파일에 둔다.
type Case struct {
	ID    string       `json:"id"` // 무작위 값. 결함과 순서를 알 수 없다
	Fault string       `json:"fault"`
	Cause triage.Cause `json:"cause"`
	TC    string       `json:"tc"`
	Point Point        `json:"point"`
	// Status는 5xx 결함이 돌려주는 상태다.
	Status int `json:"status,omitempty"`
	// Transient면 인프라 장애가 처음 실행에서만 난다. 아니면 다시 실행해도 같은 환경이 이어진다.
	Transient bool `json:"transient,omitempty"`
	// Preexisting이면 이전 버전에도 있던 제품 버그다.
	Preexisting bool `json:"preexisting,omitempty"`
}

// TCsFor는 결함이 나타날 수 있는 TC다.
func TCsFor(f Fault, p Point) []string {
	switch {
	case f.Symptom == "intermittent":
		return []string{"fc-pair"} // 요청 둘이 겹치는 TC
	case p == Order:
		return []string{"fc-order"}
	}
	return []string{"fc-cart", "fc-order"}
}

func points(f Fault) []Point {
	if f.Symptom == "intermittent" {
		return []Point{CartAdd}
	}
	return []Point{CartAdd, CartView, Order}
}

func pick[T any](r *rand.Rand, from []T) T { return from[r.IntN(len(from))] }

// Plan은 원인마다 적어도 perCause건을 결함 종류에 고르게 나누고 섞는다. 같은 seed면 같은 계획이다.
func Plan(faults []Fault, perCause int, seed uint64) []Case {
	r := rand.New(rand.NewPCG(seed, 63))
	var out []Case
	seen := map[string]bool{}
	for _, cause := range []triage.Cause{triage.Product, triage.Environment} {
		kinds := slices.DeleteFunc(slices.Clone(faults), func(f Fault) bool { return f.Cause != cause })
		if len(kinds) == 0 {
			continue
		}
		each := (perCause + len(kinds) - 1) / len(kinds)
		for _, f := range kinds {
			for range each {
				c := Case{Fault: f.ID, Cause: f.Cause, Point: pick(r, points(f))}
				c.TC = pick(r, TCsFor(f, c.Point))
				switch f.ID {
				case "app-5xx":
					c.Status = pick(r, []int{500, 503})
				case "net-5xx":
					c.Status = pick(r, []int{502, 503, 504})
				}
				if cause == triage.Environment {
					c.Transient = r.IntN(2) == 0
				} else {
					c.Preexisting = r.IntN(5) == 0
				}
				for c.ID == "" || seen[c.ID] {
					var b [6]byte
					for i := range b {
						b[i] = byte(r.IntN(256))
					}
					c.ID = "c" + hex.EncodeToString(b[:])
				}
				seen[c.ID] = true
				out = append(out, c)
			}
		}
	}
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
