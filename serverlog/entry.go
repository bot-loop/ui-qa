// Package serverlog는 판정의 입력이 되는 서버 로그 형식을 정한다.
package serverlog

import (
	"encoding/json"
	"time"
)

// Entry는 요청 하나의 로그 한 줄이다. 필드를 지우거나 뜻을 바꾸지 않는다.
type Entry struct {
	Time   time.Time `json:"time"`    // UTC, RFC 3339
	TestID string    `json:"test_id"` // x-test-id 헤더. 없으면 ""
	Method string    `json:"method"`
	Path   string    `json:"path"` // 질의 문자열 제외
	Status int       `json:"status"`
	Event  string    `json:"event"`
}

// Line은 줄바꿈으로 끝나는 JSON 한 줄을 만든다. 시각은 UTC로 바꾼다.
func (e Entry) Line() ([]byte, error) {
	e.Time = e.Time.UTC()
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
