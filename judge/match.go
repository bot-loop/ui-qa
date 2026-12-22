package judge

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/bot-loop/ui-qa/serverlog"
)

func (e Event) String() string {
	return fmt.Sprintf("%s %s %d %s", e.Method, e.Path, e.Status, e.Event)
}

func eventOf(r serverlog.Record) Event { return Event{r.Method, r.Path, r.Status, r.Event} }

// match는 TC의 로그 줄을 기대 이벤트와 대조하고 다른 점을 모두 돌려준다.
func match(e Expectation, lines []serverlog.Record) []Reason {
	used := make([]bool, len(lines))
	// find는 from부터 아직 쓰지 않은 같은 줄을 찾는다.
	find := func(want Event, from int) int {
		for i := from; i < len(lines); i++ {
			if !used[i] && eventOf(lines[i]) == want {
				return i
			}
		}
		return -1
	}
	var reasons []Reason
	var unmatched []Event
	last := -1
	for _, want := range e.Events {
		// 앞 이벤트보다 뒤에 있는 줄을 먼저 고른다. 같은 이벤트가 앞에도 있다고 순서 오류로 보지 않는다.
		i := find(want, last+1)
		if i < 0 {
			i = find(want, 0)
		}
		if i < 0 {
			unmatched = append(unmatched, want)
			continue
		}
		used[i] = true
		if e.Ordered && i < last {
			reasons = append(reasons, Reason{Code: codeOutOfOrder, Detail: want.String() + ": 앞 이벤트보다 먼저 나옴", Line: lines[i].Line})
		}
		last = max(last, i)
	}
	// 같은 줄을 모두 쓴 뒤에 분류한다. 뒤의 기대 이벤트가 쓸 줄을 mismatch의 근거로 삼지 않는다.
	for _, want := range unmatched {
		reason := Reason{Code: codeMissing, Detail: want.String()}
		for i, l := range lines {
			if !used[i] && l.Method == want.Method && l.Path == want.Path {
				reason = Reason{Code: codeMismatch, Detail: "기대 " + want.String() + ", 실제 " + eventOf(l).String(), Line: l.Line}
				break
			}
		}
		reasons = append(reasons, reason)
	}
	readOnly := []string{http.MethodGet, http.MethodHead, http.MethodOptions}
	for i, l := range lines {
		if !used[i] && !slices.Contains(readOnly, l.Method) {
			reasons = append(reasons, Reason{Code: codeUnexpectedWrite, Detail: eventOf(l).String(), Line: l.Line})
		}
	}
	return reasons
}
