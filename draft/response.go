package draft

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/bot-loop/ui-qa/testcase"
)

const (
	maxCases    = 20
	minQuote    = 5   // 이보다 짧은 인용은 근거로 보지 않는다
	maxQuestion = 300 // 옮긴 gap의 question 상한
)

// answer는 모델이 낼 수 있는 모양이다. status, expect, version 자리가 없다.
type answer struct {
	Cases []struct {
		ID       string            `json:"id"`
		Title    string            `json:"title"`
		Audience testcase.Audience `json:"audience"`
		Section  string            `json:"section"`
		Steps    []answerStep      `json:"steps"`
		Gaps     []struct {
			Kind     string `json:"kind"`
			Quote    string `json:"quote"`
			Question string `json:"question"`
		} `json:"gaps"`
	} `json:"cases"`
}

type answerStep struct {
	Text     string   `json:"text"`
	Quote    string   `json:"quote"`
	Requests []string `json:"requests"`
}

// decodeStrict는 모르는 필드가 없는 JSON 값 하나를 읽는다. 앞뒤에 다른 글이 있으면 오류다.
func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("JSON 값 뒤에 다른 내용이 있음")
	}
	return nil
}

// check는 응답을 TC 초안으로 바꾼다. 하나라도 어긋나면 전체를 거부한다.
func check(res Response, s Spec, app App) (Result, error) {
	if res.Truncated {
		return Result{}, errors.New("잘린 응답")
	}
	var a answer
	if err := decodeStrict([]byte(res.Text), &a); err != nil {
		return Result{}, err
	}
	if len(a.Cases) < 1 || len(a.Cases) > maxCases {
		return Result{}, fmt.Errorf("cases는 1~%d개, 받은 것 %d개", maxCases, len(a.Cases))
	}
	doc := squash(s.Text)
	inDoc := func(quote string) bool { return strings.Contains(doc, squash(quote)) }
	// 단계의 근거와 순서 3의 비교 대상이 같은 조건을 쓴다.
	grounds := func(quote string) bool {
		return utf8.RuneCountInString(squash(quote)) >= minQuote && inDoc(quote)
	}
	seen := map[string]bool{}
	var result Result
	for _, in := range a.Cases {
		switch {
		case in.ID == testcase.SeedID:
			return Result{}, fmt.Errorf("id %q는 seed 테스트의 id", in.ID)
		case seen[in.ID]:
			return Result{}, fmt.Errorf("id %q가 두 번 나옴", in.ID)
		case slices.Contains(s.Taken, in.ID):
			return Result{}, fmt.Errorf("id %q의 TC가 이미 있음", in.ID)
		}
		seen[in.ID] = true
		// 문서에 없는 제목은 tc lint가 오류로 본다.
		if in.Section != "" && !testcase.HasSection(s.Text, in.Section) {
			return Result{}, fmt.Errorf("id %q의 section %q가 문서의 제목에 없음", in.ID, in.Section)
		}

		c := testcase.Case{
			ID: in.ID, Title: in.Title, Audience: in.Audience, Status: testcase.Draft,
			Source: testcase.Source{Doc: s.Path, Section: in.Section},
		}
		if in.Audience == testcase.Agent {
			c.Expect = "e2e/expect/" + in.ID + ".yaml"
		}
		var gaps []testcase.Gap
		for _, g := range in.Gaps {
			gaps = append(gaps, testcase.Gap{Kind: g.Kind, Quote: g.Quote, Question: g.Question})
		}
		var moved []testcase.Gap
		move := func(kind, quote, question string) {
			moved = append(moved, testcase.Gap{Kind: kind, Quote: quote, Question: truncate(question, maxQuestion)})
		}

		// 규칙의 순서는 설계 문서의 표를 따른다.
		var grounded []answerStep
		for _, step := range in.Steps {
			if !grounds(step.Quote) {
				move("undefined", step.Quote, "문서에서 근거를 찾지 못함: "+step.Text)
				continue
			}
			grounded = append(grounded, step)
		}
		var known []answerStep
		// 순서 3의 비교 대상. 근거가 되지 않는 인용은 모델의 gap이든 순서 1이 옮긴 gap이든 넣지 않는다.
		var blocked []testcase.Gap
		for _, g := range gaps {
			if grounds(g.Quote) {
				blocked = append(blocked, g)
			}
		}
		for _, step := range grounded {
			if unknown := unknownRequest(step.Requests, app.Routes); unknown != nil {
				move("conflict", step.Quote, fmt.Sprintf("앱에 없는 요청 %s: %s", *unknown, step.Text))
				blocked = append(blocked, moved[len(moved)-1])
				continue
			}
			known = append(known, step)
		}
		// gap에 적힌 문구는 단계로도 남기지 않는다.
		for _, step := range known {
			if overlaps(step.Quote, blocked) {
				result.Dropped++
				continue
			}
			c.Steps = append(c.Steps, testcase.Step{Text: step.Text, Quote: step.Quote})
		}
		c.Gaps = append(gaps, moved...)
		for i := range c.Gaps {
			if !inDoc(c.Gaps[i].Quote) {
				c.Gaps[i].Quote = ""
			}
		}
		if len(c.Steps) == 0 && len(c.Gaps) == 0 {
			return Result{}, fmt.Errorf("id %q에 단계와 gaps가 모두 없음", in.ID)
		}
		// 필드 규칙은 TC 파일을 읽는 코드로 확인한다.
		if _, err := testcase.Marshal(c); err != nil {
			return Result{}, err
		}
		result.Cases = append(result.Cases, c)
		result.Moved += len(moved)
	}
	return result, nil
}

// unknownRequest는 routes에 없는 첫 "메서드 경로"를 돌려준다. 모두 있으면 nil이다.
func unknownRequest(requests []string, routes []Route) *string {
	for _, request := range requests {
		if !slices.ContainsFunc(routes, func(r Route) bool { return r.Method+" "+r.Path == request }) {
			return &request
		}
	}
	return nil
}

// overlaps는 quote가 어느 gap의 인용과 같거나 한쪽이 다른 쪽을 포함하는지 본다.
// 빈 인용은 모든 문구에 포함되므로 gaps에는 근거가 되는 인용만 넣는다.
func overlaps(quote string, gaps []testcase.Gap) bool {
	q := squash(quote)
	return slices.ContainsFunc(gaps, func(g testcase.Gap) bool {
		other := squash(g.Quote)
		return strings.Contains(q, other) || strings.Contains(other, q)
	})
}

// squash는 이어진 공백과 줄바꿈을 하나로 줄인다.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func truncate(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}
