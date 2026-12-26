package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
)

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"x"}, {"run"}, {"ask"}, {"score"}, {"app"}, {"front", "--addr", "a"},
		{"up", "--kind"}, {"ask", "--out", "a", "--kind"}, {"check", "extra"}} {
		if err := run(t.Context(), args, io.Discard); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

// 사람이 기준을 정하지 않은 지금의 criteria.yaml로는 증거를 모으거나 모델을 부르지 못한다.
func TestUndecidedCriteriaBlocks(t *testing.T) {
	t.Chdir("../../../..")
	criteria, err := failurecause.LoadCriteria(criteriaPath)
	if err == nil {
		t.Skipf("기준을 정함: %s", criteria.Model)
	}
	for _, name := range []string{"run", "ask", "score"} {
		out := filepath.Join(t.TempDir(), "x")
		if err := run(t.Context(), []string{name, "--out", out}, io.Discard); !errors.Is(err, failurecause.ErrUndecided) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: 폴더가 생김", name)
		}
	}
}

// 시험 묶음에 계획이 쓰는 TC가 모두 있어야 한다.
func TestSpecTitles(t *testing.T) {
	spec, err := os.ReadFile("../../tests/failure-cause.spec.ts")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range testPattern.FindAllStringSubmatch(string(spec), -1) {
		ids = append(ids, m[2])
	}
	for _, c := range failurecause.Plan(failurecause.Faults, 60, 1) {
		if !slices.Contains(ids, c.TC) {
			t.Fatalf("시험 묶음에 없는 TC: %s", c.TC)
		}
	}
	if strings.Count(string(spec), "\ntest(") != len(ids) {
		t.Errorf("읽지 못한 테스트가 있음: %v", ids)
	}
}

func TestPodFacts(t *testing.T) {
	at := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		status string
		want   []string
	}{
		"oom": {`"containerStatuses":[{"restartCount":1,"state":{"waiting":{"reason":"CrashLoopBackOff"}},
			"lastState":{"terminated":{"reason":"OOMKilled","exitCode":137,"finishedAt":"2026-12-24T00:00:00Z"}}}]`,
			[]string{"memory_limit 40Mi", "container_terminated OOMKilled, exit code 137", "container_waiting CrashLoopBackOff", "container_restarts 1"}},
		"unscheduled": {`"conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"Insufficient cpu"}]`,
			[]string{"memory_limit 40Mi", "pod_not_scheduled Unschedulable: Insufficient cpu"}},
	} {
		t.Run(name, func(t *testing.T) {
			var p podStatus
			raw := `{"spec":{"containers":[{"resources":{"limits":{"memory":"40Mi"}}}]},"status":{` + c.status + `}}`
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range p.facts(at) {
				got = append(got, f.What+" "+f.Detail)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%q", got)
			}
		})
	}
}

func TestSameMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "meta.json")
	m := meta{CriteriaCommit: "a", Commit: "b", Cases: 120}
	for range 2 {
		if err := sameMeta(path, m); err != nil {
			t.Fatal(err)
		}
	}
	m.Commit = "c"
	if err := sameMeta(path, m); err == nil {
		t.Error("다른 커밋으로 이어서 모음")
	}
}
