package guard

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

const (
	headSHA = "1111111111111111111111111111111111111111"
	labelAt = "2026-01-01T10:00:05Z"
)

type obj = map[string]any

// fakeGitHub는 승인되는 PR의 응답이다. 사례마다 한 곳을 바꾼다.
type fakeGitHub struct {
	pr       obj
	activity []obj
	events   []obj
	status   map[string]int // 경로 → 오류 상태
}

func labelEvent(event, actor, at string) obj {
	return obj{
		"event": event, "created_at": at, "performed_via_github_app": nil,
		"actor": obj{"login": actor, "type": "User"}, "label": obj{"name": ApprovalLabel},
	}
}

const (
	pullPath     = "/repos/o/r/pulls/7"
	activityPath = "/repos/fork/r/activity"
	eventsPath   = "/repos/o/r/issues/7/events"
)

func approved() *fakeGitHub {
	return &fakeGitHub{
		pr: obj{
			"user":   obj{"login": "author"},
			"head":   obj{"sha": headSHA, "ref": "feat/x", "repo": obj{"full_name": "fork/r"}},
			"labels": []obj{{"name": ApprovalLabel}},
		},
		activity: []obj{{"after": headSHA, "timestamp": "2026-01-01T10:00:00Z", "actor": obj{"login": "pusher"}}},
		events:   []obj{labelEvent("labeled", "owner", labelAt)},
		status:   map[string]int{},
	}
}

func (f *fakeGitHub) client(t *testing.T) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := f.status[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
			return
		}
		var body any
		switch r.URL.Path {
		case pullPath:
			body = f.pr
		case activityPath:
			if got := r.URL.Query().Get("ref"); got != "refs/heads/feat/x" || r.URL.Query().Get("per_page") != "100" {
				t.Errorf("activity 조회 %q", r.URL.RawQuery)
			}
			body = f.activity
		case eventsPath:
			body = f.events
		default:
			t.Errorf("모르는 경로 %q", r.URL.Path)
		}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	c, err := NewClient(server.URL, "o/r", "token")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestApproval(t *testing.T) {
	const (
		pass = iota
		deny
		unknown
	)
	actor := func(login, kind string) func(*fakeGitHub) {
		return func(f *fakeGitHub) { f.events[0]["actor"] = obj{"login": login, "type": kind} }
	}
	// 응답은 최근 활동이 먼저다.
	earlierPush := func(login string) func(*fakeGitHub) {
		return func(f *fakeGitHub) {
			f.activity = append(f.activity, obj{
				"after": "2222222222222222222222222222222222222222", "timestamp": "2026-01-01T09:00:00Z",
				"actor": obj{"login": login},
			})
		}
	}
	for _, c := range []struct {
		name string
		edit func(*fakeGitHub)
		want int
	}{
		{"approved", func(*fakeGitHub) {}, pass},
		{"relabeled", func(f *fakeGitHub) {
			f.events = append([]obj{
				labelEvent("labeled", "author", "2026-01-01T09:00:00Z"),
				labelEvent("unlabeled", "author", "2026-01-01T09:00:01Z"),
			}, f.events...)
		}, pass},
		{"other_label_later", func(f *fakeGitHub) {
			e := labelEvent("unlabeled", "owner", "2026-01-01T11:00:00Z")
			e["label"] = obj{"name": "enhancement"}
			f.events = append(f.events, e)
		}, pass},
		{"earlier_push_by_other", earlierPush("helper"), pass},

		{"no_label", func(f *fakeGitHub) { f.pr["labels"] = []obj{{"name": "enhancement"}} }, deny},
		{"no_event", func(f *fakeGitHub) { f.events = []obj{} }, deny},
		{"label_removed", func(f *fakeGitHub) {
			f.events = append(f.events, labelEvent("unlabeled", "owner", "2026-01-01T10:00:06Z"))
		}, deny},
		{"removed_same_second", func(f *fakeGitHub) {
			f.events = append(f.events, labelEvent("unlabeled", "owner", labelAt))
		}, deny},
		{"bot_actor", actor("helper[bot]", "Bot"), deny},
		{"github_app", func(f *fakeGitHub) { f.events[0]["performed_via_github_app"] = obj{"slug": "x"} }, deny},
		{"author", actor("author", "User"), deny},
		{"author_case", actor("Author", "User"), deny},
		{"last_pusher", actor("PUSHER", "User"), deny},
		{"earlier_pusher", earlierPush("Owner"), deny},
		{"pushed_after_label", func(f *fakeGitHub) { f.activity[0]["timestamp"] = "2026-01-01T10:00:06Z" }, deny},
		{"same_second", func(f *fakeGitHub) { f.activity[0]["timestamp"] = labelAt }, deny},
		{"same_second_fraction", func(f *fakeGitHub) {
			f.events[0]["created_at"] = "2026-01-01T10:00:05.900Z"
			f.activity[0]["timestamp"] = "2026-01-01T10:00:05.100Z"
		}, deny},

		{"stale_head", func(f *fakeGitHub) {
			f.pr["head"].(obj)["sha"] = "2222222222222222222222222222222222222222"
		}, unknown},
		{"activity_mismatch", func(f *fakeGitHub) {
			f.activity[0]["after"] = "2222222222222222222222222222222222222222"
		}, unknown},
		{"no_activity", func(f *fakeGitHub) { f.activity = []obj{} }, unknown},
		{"push_without_actor", func(f *fakeGitHub) { f.activity[0]["actor"] = nil }, unknown},
		{"earlier_push_without_actor", earlierPush(""), unknown},
		{"push_without_time", func(f *fakeGitHub) { delete(f.activity[0], "timestamp") }, unknown},
		{"no_author", func(f *fakeGitHub) { f.pr["user"] = nil }, unknown},
		{"deleted_fork", func(f *fakeGitHub) { f.pr["head"].(obj)["repo"] = nil }, unknown},
		{"pull_forbidden", func(f *fakeGitHub) { f.status[pullPath] = http.StatusForbidden }, unknown},
		{"events_forbidden", func(f *fakeGitHub) { f.status[eventsPath] = http.StatusForbidden }, unknown},
		{"activity_limited", func(f *fakeGitHub) { f.status[activityPath] = http.StatusTooManyRequests }, unknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := approved()
			c.edit(f)
			approver, err := CheckApproval(t.Context(), f.client(t), 7, headSHA)
			got := pass
			switch {
			case errors.Is(err, ErrNotApproved):
				got = deny
			case err != nil:
				got = unknown
			}
			wantApprover := ""
			if c.want == pass {
				wantApprover = "owner"
			}
			if got != c.want || approver != wantApprover {
				t.Errorf("got=%d want=%d approver=%q err=%v", got, c.want, approver, err)
			}
		})
	}
}
