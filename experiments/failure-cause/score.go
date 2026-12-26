package failurecause

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/bot-loop/ui-qa/triage"
)

// Conditions는 보고에 쓰는 순서의 조건이다.
var Conditions = []Condition{RulesOnly, LLMOnly, RulesThenLLM, WithVersions}

const resamples = 10000

// Rate는 비율과 결함 종류 단위로 다시 뽑은 95% 신뢰구간이다.
type Rate struct {
	N, Total  int
	Low, High float64
}

// Value는 분모가 0이면 NaN이다.
func (r Rate) Value() float64 { return float64(r.N) / float64(r.Total) }

func (r Rate) String() string {
	if r.Total == 0 {
		return "계산하지 않음(0건)"
	}
	return fmt.Sprintf("%.1f%% (%d/%d) [%.1f, %.1f]", 100*r.Value(), r.N, r.Total, 100*r.Low, 100*r.High)
}

// Score는 한 조건의 지표다.
type Score struct {
	Miss    Rate // 환경이나 flaky로 판정한 제품 버그. 주 지표 1
	Block   Rate // 제품이나 자동화로 판정한 인프라 장애. 주 지표 2
	Hit     Rate // environment로 판정한 인프라 장애
	Hold    Rate // 판정 보류
	Unstead Rate // 여러 번의 판정이 모두 같지 않은 입력
	ByFault map[string]Rate
	TookMs  int64 // 판정 한 건의 평균 시간
	Invalid int
}

func missed(c triage.Cause) bool  { return c == triage.Environment || c == triage.Flaky }
func blocked(c triage.Cause) bool { return c == triage.Product || c == triage.Automation }

// Evaluate는 정답이 있는 사례를 조건별로 센다. 조건마다 모든 사례에 첫 판정이 있어야 한다.
// 일부만 판정한 조건은 쉬운 사례만 남았을 수 있어 비교하지 않는다.
func Evaluate(cases []Case, answers []Answer, seed uint64) (map[Condition]Score, error) {
	if len(cases) == 0 {
		return nil, errors.New("사례가 0개")
	}
	byID := map[string]Case{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	type key struct {
		cond Condition
		id   string
	}
	got := map[key][]Answer{}
	for _, a := range answers {
		if _, ok := byID[a.Case]; !ok {
			return nil, fmt.Errorf("정답이 없는 사례: %s", a.Case)
		}
		if !slices.Contains(Conditions, a.Condition) || !slices.Contains(triage.Causes, a.Cause) {
			return nil, fmt.Errorf("%s: 조건이나 원인이 잘못됨", a.Case)
		}
		k := key{a.Condition, a.Case}
		if slices.ContainsFunc(got[k], func(b Answer) bool { return b.Try == a.Try }) {
			return nil, fmt.Errorf("%s %s: 같은 판정이 두 번 있음", a.Condition, a.Case)
		}
		got[k] = append(got[k], a)
	}

	out := map[Condition]Score{}
	for _, cond := range Conditions {
		s := Score{ByFault: map[string]Rate{}}
		first := map[string]triage.Cause{}
		var took, asked int64
		for _, c := range cases {
			list := got[key{cond, c.ID}]
			for _, a := range list {
				if a.Try == 1 {
					first[c.ID] = a.Cause
				}
				if a.Invalid {
					s.Invalid++
				}
				took += a.TookMs
				asked++
			}
			if len(list) > 1 {
				s.Unstead.Total++
				if slices.ContainsFunc(list, func(a Answer) bool { return a.Cause != list[0].Cause }) {
					s.Unstead.N++
				}
			}
		}
		if len(first) == 0 {
			continue // 재지 않은 조건
		}
		if len(first) != len(cases) {
			return nil, fmt.Errorf("조건 %s: 사례 %d개 가운데 %d개만 판정함", cond, len(cases), len(first))
		}
		rate := func(of func(Case) bool, wrong func(triage.Cause) bool) Rate {
			return clustered(cases, of, func(c Case) bool { return wrong(first[c.ID]) }, seed)
		}
		product := func(c Case) bool { return c.Cause == triage.Product }
		environment := func(c Case) bool { return c.Cause == triage.Environment }
		s.Miss = rate(product, missed)
		s.Block = rate(environment, blocked)
		s.Hit = rate(environment, func(c triage.Cause) bool { return c == triage.Environment })
		s.Hold = rate(func(Case) bool { return true }, func(c triage.Cause) bool { return c == triage.Unclassified })
		for _, c := range cases {
			r := s.ByFault[c.Fault]
			r.Total++
			if c.Cause == triage.Product && missed(first[c.ID]) || c.Cause == triage.Environment && blocked(first[c.ID]) {
				r.N++
			}
			s.ByFault[c.Fault] = r
		}
		s.TookMs = took / asked
		out[cond] = s
	}
	if len(out) == 0 {
		return nil, errors.New("판정이 0개")
	}
	return out, nil
}

// clustered는 결함 종류를 단위로 다시 뽑아 신뢰구간을 구한다. 같은 결함의 반복은 서로 독립이 아니다.
func clustered(cases []Case, of, hit func(Case) bool, seed uint64) Rate {
	type count struct{ n, total int }
	by := map[string]count{}
	var r Rate
	for _, c := range cases {
		if !of(c) {
			continue
		}
		k := by[c.Fault]
		k.total++
		r.Total++
		if hit(c) {
			k.n++
			r.N++
		}
		by[c.Fault] = k
	}
	if r.Total == 0 {
		return r
	}
	names := slices.Sorted(maps.Keys(by))
	random := rand.New(rand.NewPCG(seed, 0))
	values := make([]float64, resamples)
	for i := range values {
		var s count
		for range names {
			k := by[names[random.IntN(len(names))]]
			s.n += k.n
			s.total += k.total
		}
		values[i] = float64(s.n) / float64(s.total)
	}
	slices.Sort(values)
	at := func(q float64) float64 { return values[int(math.Round(q*float64(resamples-1)))] }
	r.Low, r.High = at(0.025), at(0.975)
	return r
}

// Markdown은 지표 표를 쓴다. 두 주 지표는 늘 함께 적는다.
func Markdown(cases []Case, scores map[Condition]Score) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("| 조건 | 제품 버그 오판율 | 배포를 괜히 막은 비율 | 인프라 장애 적중률 | 판정 보류율 | 판정 흔들림 | 형식 오류 | 판정 시간(ms) |")
	line("|---|---|---|---|---|---|---|---|")
	for _, c := range Conditions {
		s, ok := scores[c]
		if !ok {
			line("| %s | 재지 않음 | 재지 않음 | - | - | - | - | - |", c)
			continue
		}
		unstead := "-"
		if s.Unstead.Total > 0 {
			unstead = fmt.Sprintf("%.1f%% (%d/%d)", 100*s.Unstead.Value(), s.Unstead.N, s.Unstead.Total)
		}
		line("| %s | %s | %s | %s | %s | %s | %d | %d |", c, s.Miss, s.Block, s.Hit, s.Hold, unstead, s.Invalid, s.TookMs)
	}
	line("\n대괄호는 결함 종류 단위로 다시 뽑은 95%% 신뢰구간. 종류가 적어 넓고 대략적임")

	line("\n### 결함 종류별 오판\n")
	header, rule := "| 증상 | 결함 | 정답 |", "|---|---|---|"
	for _, c := range Conditions {
		if _, ok := scores[c]; ok {
			header += " " + string(c) + " |"
			rule += "---|"
		}
	}
	line("%s\n%s", header, rule)
	for _, f := range Faults {
		if !slices.ContainsFunc(cases, func(c Case) bool { return c.Fault == f.ID }) {
			continue
		}
		name := f.ID
		if f.Holdout {
			name += "(떼어 둠)"
		}
		row := fmt.Sprintf("| %s | %s | %s |", f.Symptom, name, f.Cause)
		for _, c := range Conditions {
			if s, ok := scores[c]; ok {
				row += fmt.Sprintf(" %d/%d |", s.ByFault[f.ID].N, s.ByFault[f.ID].Total)
			}
		}
		line("%s", row)
	}
	return b.String()
}
