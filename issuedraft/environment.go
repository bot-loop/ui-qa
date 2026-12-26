package issuedraft

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bot-loop/ui-qa/triage"
)

const maxHits = 50

// EnvironmentInput은 환경 버그 초안 하나의 입력이다.
type EnvironmentInput struct {
	Week  triage.Week
	Group triage.EnvGroup

	Container  string // 이슈를 올릴 저장소
	Repository string // 실행이 있는 저장소. 이슈를 올릴 저장소와 다를 수 있다

	EvidenceRef, Situation string
}

// symptomText는 증상의 이름과 먼저 확인할 것이다. 자세한 표는 docs/environment-bugs.md에 있다.
var symptomText = map[triage.Symptom]struct {
	name   string
	checks []string
}{
	triage.DNS: {"이름 풀이 실패", []string{"DNS 서버의 상태와 부하", "주소를 잘못 적은 설정", "외부 서비스의 장애"}},
	triage.ConnectionRefused: {"연결 거부", []string{
		"대상이 준비되기 전에 요청을 보냈는지(준비 완료 시각과 첫 요청 시각)",
		"대상이 실행 중에 죽었는지(종료 이유, `OOMKilled`)", "제품 코드 때문에 죽었는지"}},
	triage.ConnectionReset: {"연결 끊김", []string{
		"대상이 실행 중에 죽거나 다시 시작했는지(종료 이유, `OOMKilled`)", "앞단 프록시가 연결을 끊었는지"}},
	triage.ConnectTimeout:     {"연결 시간 초과", []string{"대상 Pod이 떴는지(`Unschedulable`, `ImagePullBackOff`)", "네트워크 정책과 방화벽"}},
	triage.NetworkUnreachable: {"네트워크에 닿지 못함", []string{"러너와 노드의 네트워크 상태"}},
	triage.ConnectionOther:    {"그 밖의 연결 오류", []string{"증거의 trace에서 실제 오류 코드"}},
	triage.NavigationTimeout: {"화면 이동과 요청의 시간 초과", []string{
		"CPU 제한에 걸렸는지", "같은 시각에 함께 돈 테스트 수", "제품의 응답이 느려졌는지"}},
	triage.LogUnreadable: {"서버 로그를 읽지 못함", []string{"로그 파일이 만들어졌는지", "저장 공간"}},
}

// ciRunID는 CI가 만드는 실행 id다. <실행 번호>-<시도>
var ciRunID = regexp.MustCompile(`^([1-9][0-9]*)-([1-9][0-9]*)$`)

// BuildEnvironment는 묶음 하나로 초안 하나를 만든다. 오류는 Build와 같다.
func BuildEnvironment(in EnvironmentInput) (Draft, error) {
	switch {
	case len(in.Group.Hits) == 0:
		return Draft{}, inputError("실패가 없는 묶음")
	case !containerPattern.MatchString(in.Container) || len(in.Container) > maxBytes["container"]:
		return Draft{}, inputError("container는 소유자/저장소 형식")
	case !containerPattern.MatchString(in.Repository):
		return Draft{}, inputError("repository는 소유자/저장소 형식")
	case strings.ContainsFunc(in.EvidenceRef, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return Draft{}, inputError("evidence-ref에 공백이나 제어 문자가 있음")
	case len(in.Situation) > maxSituation || !utf8.ValidString(in.Situation):
		return Draft{}, inputError("상황 글은 8KiB까지의 UTF-8")
	}
	return finish(Params{
		Tracker: "github", Container: in.Container, Title: environmentTitle(in.Group), Body: bodyName,
		DedupeKey: "ui-qa:environment:" + in.Group.Key, Evidence: in.EvidenceRef,
	}, []byte(environmentBody(in)), in.Situation)
}

func environmentTitle(g triage.EnvGroup) string {
	suffix := " 환경 버그 조사"
	if g.AfterFix() > 0 {
		suffix = " 환경 버그 재발 조사"
	}
	name := g.Key
	if g.Bug == nil {
		name = symptomText[g.Hits[0].Symptom].name + "(" + g.Key + ")"
	}
	return "[화면 QA] " + name + suffix
}

func environmentBody(in EnvironmentInput) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	section := func(name string) { line("\n## %s\n", name) }
	g := in.Group

	line("## 상황\n")
	if strings.TrimSpace(in.Situation) == "" {
		line("(사람이 작성)")
	} else {
		b.WriteString(block(in.Situation))
	}

	confirmed := 0
	var symptoms []triage.Symptom
	for _, s := range triage.Symptoms {
		for _, h := range g.Hits {
			if h.Symptom == s {
				symptoms = append(symptoms, s)
				break
			}
		}
	}
	for _, h := range g.Hits {
		if h.Confirmed {
			confirmed++
		}
	}
	tcs := g.TCs()
	section("묶음")
	line("- 기준: %s에 받은 실행", in.Week)
	if g.Bug == nil {
		line("- 같은 증상으로 묶음. 원인이 같은지는 확인 전")
	} else {
		line("- 등록한 버그: %s %s", span(g.Bug.ID), span(g.Bug.Note))
		if n := g.AfterFix(); n > 0 {
			line("- %s에 고쳤다고 표시한 뒤 %d번 다시 남", g.Bug.FixedAt.UTC().Format(time.RFC3339), n)
		}
		if g.Bug.Issue != "" {
			line("- 앞 이슈: <%s>", g.Bug.Issue)
		}
	}
	line("- 횟수: %d번(환경 탓으로 확정 %d, 확정 전 %d)", len(g.Hits), confirmed, len(g.Hits)-confirmed)
	line("- 처음: %s", g.First().UTC().Format(time.RFC3339))
	line("- 마지막: %s", g.Last().UTC().Format(time.RFC3339))
	line("- TC %d개: %s", len(tcs), spans(tcs))

	section("먼저 확인할 것")
	for _, s := range symptoms {
		line("- %s(%s)", symptomText[s].name, span(string(s)))
		for _, c := range symptomText[s].checks {
			line("  - %s", c)
		}
	}
	line("- 제품 버그가 환경 문제처럼 보일 수 있음. 제품이 원인이면 확정값을 `product`로 고침")

	section("실패")
	if len(g.Hits) > maxHits {
		line("전체 %d번 가운데 마지막 %d번\n", len(g.Hits), maxHits)
	}
	line("| 시각 | 실행 | TC | 증상 | 확정 |")
	line("|---|---|---|---|---|")
	for _, h := range g.Hits[max(0, len(g.Hits)-maxHits):] {
		run := span(h.Run)
		if m := ciRunID.FindStringSubmatch(h.Run); m != nil {
			run = fmt.Sprintf("[%s](https://github.com/%s/actions/runs/%s/attempts/%s)", h.Run, in.Repository, m[1], m[2])
		}
		state := "확정 전"
		if h.Confirmed {
			state = "확정"
		}
		symptom := "모름"
		if h.Symptom != "" {
			symptom = span(string(h.Symptom))
		}
		line("| %s | %s | %s | %s | %s |", h.At.UTC().Format(time.RFC3339), run, span(h.TC), symptom, state)
	}
	line("\n- 증거는 실행 화면의 artifact에 있음. 보관 기간이 지나면 받을 수 없음")
	return b.String()
}

func spans(names []string) string {
	out := make([]string, 0, len(names))
	for i, n := range names {
		if i == maxHits {
			out = append(out, fmt.Sprintf("외 %d개", len(names)-maxHits))
			break
		}
		out = append(out, span(n))
	}
	return strings.Join(out, ", ")
}

// finish는 본문과 파라미터에 넣을 수 없는 값과 크기를 검사하고 초안을 만든다. extra는 본문에 그대로 없는 값이다.
func finish(p Params, content []byte, situation string, extra ...string) (Draft, error) {
	texts := append([]string{p.Title, string(content), p.Evidence}, extra...)
	if found := Scan(strings.Join(texts, "\n")); len(found) > 0 {
		return Draft{}, fmt.Errorf("%w: %s", ErrSensitive, strings.Join(found, ", "))
	}
	for name, size := range map[string]int{
		"title": len(p.Title), "dedupe_key": len(p.DedupeKey), "body": len(content),
	} {
		if size > maxBytes[name] {
			return Draft{}, fmt.Errorf("%s가 %d바이트를 넘음", name, maxBytes[name])
		}
	}
	sum := sha256.Sum256(content)
	d := Draft{
		Version: 1, Action: "create_issue", ActionVersion: ActionVersion, Params: p,
		Attachments: []Attachment{{Name: bodyName, SHA256: hex.EncodeToString(sum[:]), Size: len(content)}},
		Missing:     []string{}, Content: content,
	}
	if strings.TrimSpace(situation) == "" {
		d.Missing = append(d.Missing, "situation")
	}
	if p.Evidence == "" {
		d.Missing = append(d.Missing, "evidence")
	}
	return d, nil
}
