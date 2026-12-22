package serverlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Record는 읽은 로그 한 줄이다.
type Record struct {
	Line int    // 1부터
	Raw  string // 줄바꿈을 뺀 원문
	Entry
}

// Read는 path의 로그를 읽는다. 한 줄이라도 형식에 맞지 않으면 오류를 돌려준다.
func Read(path string) ([]Record, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	body, ok := bytes.CutSuffix(data, []byte("\n"))
	if !ok {
		return nil, errors.New("마지막 줄이 줄바꿈으로 끝나지 않음")
	}
	var records []Record
	for i, raw := range bytes.Split(body, []byte("\n")) {
		entry, err := parseEntry(raw)
		if err != nil {
			return nil, fmt.Errorf("%d번 줄: %w", i+1, err)
		}
		records = append(records, Record{Line: i + 1, Raw: string(raw), Entry: entry})
	}
	return records, nil
}

// parseEntry는 Entry의 필드가 모두 있는 JSON 객체만 받는다.
// 빠진 필드를 빈 값으로 읽으면 다른 테스트의 줄이나 다른 결과로 보인다.
func parseEntry(line []byte) (Entry, error) {
	var v struct {
		Time   *time.Time `json:"time"`
		TestID *string    `json:"test_id"`
		Method *string    `json:"method"`
		Path   *string    `json:"path"`
		Status *int       `json:"status"`
		Event  *string    `json:"event"`
	}
	if err := json.Unmarshal(line, &v); err != nil {
		return Entry{}, err
	}
	if v.Time == nil || v.TestID == nil || v.Method == nil || v.Path == nil || v.Status == nil || v.Event == nil {
		return Entry{}, errors.New("필수 필드가 없음")
	}
	return Entry{Time: *v.Time, TestID: *v.TestID, Method: *v.Method, Path: *v.Path, Status: *v.Status, Event: *v.Event}, nil
}
