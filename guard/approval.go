package guard

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ApprovalLabel은 단언 변경을 승인하는 라벨이다.
const ApprovalLabel = "단언-승인"

// PullRequest는 승인 확인에 쓰는 PR 정보다.
type PullRequest struct {
	Author, HeadSHA, HeadRepo, HeadRef string // 포크가 지워졌으면 HeadRepo는 ""
	Labels                             []string
}

// Push는 head 브랜치의 활동 하나다. 생성, 병합, 삭제도 들어간다.
type Push struct {
	SHA, Actor string
	At         time.Time
}

// LabelEvent는 라벨을 달거나 뗀 이벤트다.
type LabelEvent struct {
	Added            bool // labeled면 참, unlabeled면 거짓
	Actor, ActorType string
	ViaApp           bool
	At               time.Time
}

// ErrNotApproved로 감싼 오류는 종료 코드 1, 그 밖의 오류는 3이다.
var ErrNotApproved = errors.New("단언 변경에 유효한 승인이 없음")

// API는 승인 확인에 필요한 GitHub 조회다.
type API interface {
	PullRequest(ctx context.Context, number int) (PullRequest, error)
	// Pushes는 브랜치의 모든 활동을 최근 것부터 돌려준다.
	Pushes(ctx context.Context, repo, ref string) ([]Push, error)
	LabelEvents(ctx context.Context, number int, label string) ([]LabelEvent, error)
}

func notApproved(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrNotApproved}, args...)...)
}

// CheckApproval은 승인한 사람의 로그인 이름을 돌려준다.
func CheckApproval(ctx context.Context, api API, number int, head string) (string, error) {
	pr, err := api.PullRequest(ctx, number)
	if err != nil {
		return "", err
	}
	if pr.HeadSHA != head {
		return "", fmt.Errorf("PR의 현재 head %q가 검사 대상 %q와 다름. 새 커밋의 실행이 판정함", pr.HeadSHA, head)
	}
	if !slices.Contains(pr.Labels, ApprovalLabel) {
		return "", notApproved("%q 라벨이 없음", ApprovalLabel)
	}
	events, err := api.LabelEvents(ctx, number, ApprovalLabel)
	if err != nil {
		return "", err
	}
	var last LabelEvent
	for _, e := range events {
		// 같은 시각이면 응답에서 뒤에 온 것이 마지막이다.
		if !e.At.Before(last.At) {
			last = e
		}
	}
	switch {
	case !last.Added:
		return "", notApproved("라벨의 마지막 이벤트가 labeled가 아님")
	case last.ActorType != "User" || last.ViaApp:
		return "", notApproved("라벨을 단 %q가 사람이 아님(봇이나 GitHub App)", last.Actor)
	}
	// 이름이 비어 있으면 아래의 본인 비교가 항상 통과한다.
	if pr.Author == "" || pr.HeadRepo == "" {
		return "", errors.New("PR 작성자나 head 저장소를 확인하지 못함")
	}
	if strings.EqualFold(last.Actor, pr.Author) {
		return "", notApproved("PR 작성자 %q가 라벨을 닮", last.Actor)
	}
	pushes, err := api.Pushes(ctx, pr.HeadRepo, pr.HeadRef)
	if err != nil {
		return "", err
	}
	if len(pushes) == 0 {
		return "", fmt.Errorf("%q의 %q 브랜치 활동이 없음", pr.HeadRepo, pr.HeadRef)
	}
	push := pushes[0]
	if push.SHA != head {
		return "", fmt.Errorf("head 브랜치의 마지막 활동 %q가 head %q와 다름", push.SHA, head)
	}
	// 시각이 비어 있으면 어느 라벨이든 push보다 뒤가 된다.
	if push.At.IsZero() {
		return "", errors.New("마지막 push의 시각을 확인하지 못함")
	}
	// 앞선 push의 단언 변경도 head에 남아 있으므로 마지막 push만 보지 않는다.
	for _, p := range pushes {
		if p.Actor == "" {
			return "", fmt.Errorf("%q를 push한 사용자를 확인하지 못함", p.SHA)
		}
		if strings.EqualFold(last.Actor, p.Actor) {
			return "", notApproved("head 브랜치에 push한 %q가 라벨을 닮", last.Actor)
		}
	}
	// 같은 초면 앞뒤를 알 수 없어 승인하지 않는다.
	if last.At.Unix() <= push.At.Unix() {
		return "", notApproved("라벨(%s)이 마지막 push(%s)보다 뒤가 아님",
			last.At.UTC().Format(time.RFC3339), push.At.UTC().Format(time.RFC3339))
	}
	return last.Actor, nil
}
