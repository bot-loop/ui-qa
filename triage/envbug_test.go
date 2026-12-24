package triage

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bot-loop/ui-qa/runner"
)

var day = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

func envRun(id string, hour int, failures ...Failure) WeekRun {
	return WeekRun{
		Selection: runner.Selection{RunID: id, Mode: runner.ModeApproved, StartedAt: day.Add(time.Duration(hour) * time.Hour)},
		Failures:  failures,
	}
}

func refused(tc string, candidate Cause) Failure {
	return Failure{TC: tc, Candidate: candidate, Rules: []string{"connection"}, Symptom: ConnectionRefused}
}

func group(t *testing.T, runs []WeekRun, entries []Entry, bugs ...EnvBug) ([]EnvGroup, []EnvHit) {
	t.Helper()
	groups, unlinked, err := GroupEnvironment(runs, Confirmed{Entries: entries}, bugs)
	if err != nil {
		t.Fatal(err)
	}
	return groups, unlinked
}

func TestGroupEnvironment(t *testing.T) {
	t.Run("same_symptom_once", func(t *testing.T) {
		groups, unlinked := group(t, []WeekRun{
			envRun("r1", 5, refused("demo-c", Flaky)), envRun("r2", 1, refused("demo-a", Environment), refused("demo-b", Environment)),
		}, nil)
		if len(groups) != 1 || len(unlinked) != 0 {
			t.Fatalf("묶음 %+v, 묶지 못함 %+v", groups, unlinked)
		}
		g := groups[0]
		if g.Key != "connection_refused" || !slices.Equal(g.TCs(), []string{"demo-a", "demo-b", "demo-c"}) ||
			!g.First().Equal(day.Add(time.Hour)) || !g.Last().Equal(day.Add(5*time.Hour)) {
			t.Errorf("%+v", g)
		}
	})
	t.Run("different_symptoms", func(t *testing.T) {
		other := refused("demo-b", Environment)
		other.Symptom = DNS
		if groups, _ := group(t, []WeekRun{envRun("r1", 1, refused("demo-a", Environment), other)}, nil); len(groups) != 2 {
			t.Errorf("%+v", groups)
		}
	})
	// 같은 자료의 초안과 보고가 실행할 때마다 달라지지 않게 한다.
	t.Run("order", func(t *testing.T) {
		failure := func(tc string, s Symptom) Failure {
			return Failure{TC: tc, Candidate: Environment, Rules: []string{"connection"}, Symptom: s}
		}
		runs := []WeekRun{
			envRun("r2", 1, failure("demo-b", DNS), failure("demo-a", DNS), failure("demo-c", ConnectTimeout)),
			envRun("r1", 1, failure("demo-d", DNS), failure("demo-c", ConnectionReset), failure("demo-e", NetworkUnreachable)),
		}
		var groups []EnvGroup
		var got []string
		// 묶음은 순서가 없는 맵에서 나와, 한 번만 보면 정렬이 틀려도 우연히 맞을 수 있다.
		for range 50 {
			groups, _ = group(t, runs, nil)
			got = nil
			for _, g := range groups {
				got = append(got, g.Key)
			}
			// 많이 난 묶음이 먼저고, 수가 같으면 이름 순서다.
			if !slices.Equal(got, []string{"dns", "connect_timeout", "connection_reset", "network_unreachable"}) {
				t.Fatal(got)
			}
		}
		got = nil
		for _, h := range groups[0].Hits {
			got = append(got, h.Run+" "+h.TC)
		}
		// 시각이 같으면 실행, TC 순서다.
		if !slices.Equal(got, []string{"r1 demo-d", "r2 demo-a", "r2 demo-b"}) {
			t.Error(got)
		}
	})
	t.Run("other_cause_excluded", func(t *testing.T) {
		runs := []WeekRun{envRun("r1", 1, refused("demo-a", Environment), Failure{TC: "demo-b", Candidate: Product, Rules: []string{"server_log"}},
			Failure{TC: "demo-c", Candidate: Flaky, Rules: []string{"not_reproduced"}})}
		groups, unlinked := group(t, runs, []Entry{{Run: "r1", TC: "demo-a", Cause: Product}})
		if len(groups)+len(unlinked) != 0 {
			t.Errorf("%+v %+v", groups, unlinked)
		}
	})
	t.Run("seed_excluded", func(t *testing.T) {
		r := envRun("r1", 1, refused("demo-a", Environment))
		r.Selection.Mode = runner.ModeSeed
		if groups, _ := group(t, []WeekRun{r}, nil); len(groups) != 0 {
			t.Errorf("%+v", groups)
		}
	})
	t.Run("confirmed_without_symptom", func(t *testing.T) {
		runs := []WeekRun{envRun("r1", 1, Failure{TC: RunTC, Candidate: Unclassified})}
		entry := Entry{Run: "r1", TC: RunTC, Cause: Environment}
		if groups, unlinked := group(t, runs, []Entry{entry}); len(groups) != 0 || len(unlinked) != 1 || !unlinked[0].Confirmed {
			t.Errorf("%+v %+v", groups, unlinked)
		}
		entry.Bug = "runner-lost"
		groups, unlinked := group(t, runs, []Entry{entry}, EnvBug{ID: "runner-lost"})
		if len(groups) != 1 || groups[0].Key != "runner-lost" || len(unlinked) != 0 {
			t.Errorf("%+v %+v", groups, unlinked)
		}
	})
	t.Run("old_triage_json", func(t *testing.T) {
		f := refused("demo-a", Environment)
		f.Symptom = ""
		if groups, _ := group(t, []WeekRun{envRun("r1", 1, f)}, nil); len(groups) != 1 || groups[0].Key != "connection_other" {
			t.Errorf("%+v", groups)
		}
	})
	t.Run("unknown_bug", func(t *testing.T) {
		c := Confirmed{Entries: []Entry{{Run: "r1", TC: "demo-a", Cause: Environment, Bug: "none"}}}
		if _, _, err := GroupEnvironment(nil, c, nil); err == nil {
			t.Error("오류가 나야 함")
		}
	})
	t.Run("after_fix", func(t *testing.T) {
		runs := []WeekRun{envRun("r1", 1, refused("demo-a", Environment)), envRun("r2", 5, refused("demo-a", Environment))}
		bug := EnvBug{ID: "shop-start", Symptom: ConnectionRefused, FixedAt: day.Add(3 * time.Hour)}
		groups, _ := group(t, runs, nil, bug)
		if len(groups) != 1 || groups[0].AfterFix() != 1 {
			t.Errorf("%+v", groups)
		}
		bug.FixedAt = time.Time{}
		if groups, _ := group(t, runs, nil, bug); groups[0].AfterFix() != 0 {
			t.Error("고치지 않은 버그는 다시 난 것이 아님")
		}
	})
}

func TestParseEnvBugs(t *testing.T) {
	const good = `version: 1
bugs:
  - {id: shop-start, symptom: connection_refused, issue: "https://github.com/o/r/issues/3", fixed_at: "2026-12-08T00:00:00Z", note: 준비 전에 요청함}
  - {id: runner-lost, note: 러너가 멈춤}
  - {id: disk-full, note: 저장 공간 부족}
`
	bugs, err := parseEnvBugs([]byte(good))
	if err != nil || len(bugs) != 3 || !bugs[0].FixedAt.Equal(day) || !bugs[1].FixedAt.IsZero() {
		t.Fatalf("%+v, %v", bugs, err)
	}
	for name, c := range map[string][2]string{
		"version":         {"version: 1", "version: 2"},
		"no_version":      {"version: 1\n", ""},
		"unknown_field":   {"id: runner-lost,", "id: runner-lost, why: 확인,"},
		"id":              {"id: runner-lost", "id: Runner"},
		"id_is_symptom":   {"id: runner-lost", "id: dns"},
		"duplicate_id":    {"id: runner-lost", "id: shop-start"},
		"symptom":         {"symptom: connection_refused", "symptom: slow"},
		"same_symptom":    {"id: runner-lost,", "id: runner-lost, symptom: connection_refused,"},
		"issue":           {"/issues/3", "/pull/3"},
		"fixed_at":        {"2026-12-08T00:00:00Z", "2026-12-08"},
		"note_empty":      {"note: 러너가 멈춤", `note: " "`},
		"note_long":       {"note: 러너가 멈춤", "note: " + strings.Repeat("가", maxNote+1)},
		"note_line_break": {"note: 러너가 멈춤", `note: "a\nb"`},
	} {
		t.Run(name, func(t *testing.T) {
			bad := strings.Replace(good, c[0], c[1], 1)
			if bad == good {
				t.Fatal("바뀐 것이 없음")
			}
			if _, err := parseEnvBugs([]byte(bad)); err == nil {
				t.Error("오류가 나야 함")
			}
		})
	}
}

func TestConfirmedBug(t *testing.T) {
	const head = "version: 1\nweek: 2026-W50\nconfirmed:\n  - {run: r1, tc: demo-a, note: 확인, "
	c, err := parseConfirmed([]byte(head+"cause: environment, bug: shop-start}\n"), "2026-W50")
	if err != nil || c.Entries[0].Bug != "shop-start" {
		t.Fatalf("%+v, %v", c, err)
	}
	for _, tail := range []string{"cause: product, bug: shop-start}\n", "cause: environment, bug: Shop}\n"} {
		if _, err := parseConfirmed([]byte(head+tail), "2026-W50"); err == nil {
			t.Errorf("%q: 오류가 나야 함", tail)
		}
	}
}
