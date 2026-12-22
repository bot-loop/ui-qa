// Package evidence는 TC마다 trace, 영상, 서버 로그, 판정을 한 폴더에 모은다.
// 계약은 docs/design/v0.1.md의 #7 절.
package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/bot-loop/ui-qa/judge"
	"github.com/bot-loop/ui-qa/report"
)

// Manifest는 TC 폴더에 든 파일과 없는 파일이다.
type Manifest struct {
	RunID   string    `json:"run_id"`
	TC      string    `json:"tc"`
	Files   []File    `json:"files"`
	Missing []Missing `json:"missing"`
}

// File은 TC 폴더에 든 파일 하나다. Name은 폴더 기준 경로다.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Missing은 모으지 못한 파일과 이유다.
type Missing struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

var (
	// ErrRefused는 입력이 증거를 만들 수 있는 실행이 아니라는 뜻이다. 폴더를 만들지 않는다.
	ErrRefused = errors.New("증거를 만들 수 없는 입력")
	// ErrIncomplete는 통과한 TC에 필수 증거가 없다는 뜻이다. 폴더와 manifest는 남긴다.
	ErrIncomplete = errors.New("통과한 TC에 필수 증거가 없음")
)

type limits struct{ file, run int64 }

var defaultLimits = limits{file: 100 << 20, run: 1 << 30}

// 화면을 연 TC에 Playwright가 남기는 첨부와 증거 파일 이름이다.
var recordings = []struct{ attachment, base, ext string }{
	{"trace", "trace", ".zip"},
	{"video", "video", ".webm"},
}

// Collect는 runDir/<TC id>/를 만든다. 대상 폴더가 이미 있으면 오류다.
// 보고서와 판정의 TC가 하나씩 맞지 않거나 대상이 127.0.0.1이 아니면 ErrRefused다.
func Collect(runDir string, r report.Report, run judge.Run) ([]Manifest, error) {
	return collect(runDir, r, run, defaultLimits)
}

func collect(runDir string, r report.Report, run judge.Run, limit limits) ([]Manifest, error) {
	// trace에는 DOM, 요청, 응답이 들어가고 가림 기능이 없다.
	server, err := url.Parse(r.ServerURL)
	if err != nil || server.Hostname() != "127.0.0.1" {
		return nil, fmt.Errorf("%w: 대상 주소 %q의 호스트가 127.0.0.1이 아님", ErrRefused, r.ServerURL)
	}
	tests, err := matchTests(r, run)
	if err != nil {
		return nil, err
	}
	// 링크를 푼 실행 폴더에 _raw/artifacts를 붙인다. artifacts 자체가 밖을 가리키는 링크면 모든 첨부가 거부된다.
	root, err := resolve(runDir)
	if err != nil {
		return nil, err
	}
	c := collector{artifacts: filepath.Join(root, "_raw", "artifacts"), limit: limit}

	manifests := []Manifest{}
	var incomplete []string
	for i, result := range run.Results {
		m := Manifest{RunID: run.RunID, TC: result.TC, Files: []File{}, Missing: []Missing{}}
		dir := filepath.Join(runDir, result.TC)
		if err := os.Mkdir(dir, 0o755); err != nil {
			return manifests, err
		}
		if err := c.fill(dir, &m, result, tests[i]); err != nil {
			return manifests, errors.Join(fmt.Errorf("%s: %w", result.TC, err), os.RemoveAll(dir))
		}
		manifests = append(manifests, m)
		if result.ScreenStatus == "passed" {
			for _, missing := range m.Missing {
				incomplete = append(incomplete, result.TC+"/"+missing.Name)
			}
		}
	}
	if len(incomplete) > 0 {
		return manifests, fmt.Errorf("%w: %s", ErrIncomplete, strings.Join(incomplete, ", "))
	}
	return manifests, nil
}

// matchTests는 판정 순서대로 보고서의 테스트를 돌려준다.
// TC id는 폴더 이름이 되므로 형식을 확인하고, 어느 쪽에만 있는 TC가 있으면 거부한다.
func matchTests(r report.Report, run judge.Run) ([]report.Test, error) {
	byTC := map[string]report.Test{}
	for _, t := range r.Tests {
		byTC[t.TC] = t
	}
	if len(byTC) != len(r.Tests) || len(r.Tests) != len(run.Results) {
		return nil, fmt.Errorf("%w: 보고서의 테스트 %d개와 판정 %d개가 하나씩 맞지 않음", ErrRefused, len(r.Tests), len(run.Results))
	}
	tests := make([]report.Test, len(run.Results))
	seen := map[string]bool{}
	for i, result := range run.Results {
		t, ok := byTC[result.TC]
		if !ok || seen[result.TC] || !judge.ValidID(result.TC) {
			return nil, fmt.Errorf("%w: TC %q", ErrRefused, result.TC)
		}
		seen[result.TC] = true
		tests[i] = t
	}
	return tests, nil
}

type collector struct {
	artifacts string
	limit     limits
	total     int64 // 실행 전체에 쓴 크기
}

func (c *collector) fill(dir string, m *Manifest, result judge.Result, t report.Test) error {
	for _, rec := range recordings {
		count := 0
		for _, a := range t.Attachments {
			if a.Name != rec.attachment {
				continue
			}
			count++
			if err := c.attachment(dir, numbered(rec.base, count, rec.ext), m, a); err != nil {
				return err
			}
		}
		if count == 0 {
			m.Missing = append(m.Missing, Missing{Name: rec.base + rec.ext, Reason: rec.attachment + " 첨부가 없음"})
		}
	}

	var log strings.Builder
	for _, line := range result.LogLines {
		log.WriteString(line + "\n")
	}
	if err := c.write(dir, "server-log.jsonl", m, strings.NewReader(log.String())); err != nil {
		return err
	}
	verdict, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	if err := c.write(dir, "verdict.json", m, bytes.NewReader(append(verdict, '\n'))); err != nil {
		return err
	}

	screens := map[string]int{}
	for _, a := range t.Attachments {
		name, ok := strings.CutPrefix(a.Name, "screen:")
		if !ok {
			continue
		}
		if !judge.ValidID(name) {
			return fmt.Errorf("화면 이름 형식 오류: %q", name)
		}
		if err := os.MkdirAll(filepath.Join(dir, "screens"), 0o755); err != nil {
			return err
		}
		screens[name]++
		if err := c.attachment(dir, "screens/"+numbered(name, screens[name], ".png"), m, a); err != nil {
			return err
		}
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), append(data, '\n'), 0o644)
}

// numbered는 같은 이름의 n번째 첨부 이름이다. TC id 형식에는 점이 없어 다른 화면 이름과 겹치지 않는다.
func numbered(base string, n int, ext string) string {
	if n == 1 {
		return base + ext
	}
	return fmt.Sprintf("%s.%d%s", base, n, ext)
}

// empty는 내용이 없는 첨부를 missing에 적는다. 보고서는 테스트 코드가 바꿀 수 있어 빈 첨부를 증거로 치지 않는다.
func (m *Manifest) empty(name string, a report.Attachment) {
	m.Missing = append(m.Missing, Missing{Name: name, Reason: a.Name + " 첨부가 비었음"})
}

// attachment는 첨부의 파일이나 본문을 dir/name에 쓴다.
// 보고서는 테스트 코드가 바꿀 수 있으므로 파일은 artifacts 아래의 일반 파일만 받는다.
func (c *collector) attachment(dir, name string, m *Manifest, a report.Attachment) (err error) {
	if a.Path == "" {
		if len(a.Body) == 0 {
			m.empty(name, a)
			return nil
		}
		return c.write(dir, name, m, bytes.NewReader(a.Body))
	}
	path, err := resolve(a.Path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(c.artifacts, path)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("첨부 경로 %q가 %q 밖을 가리킴", a.Path, c.artifacts)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("첨부 경로 %q가 일반 파일이 아님", a.Path)
	}
	if info.Size() == 0 {
		m.empty(name, a)
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return c.write(dir, name, m, f)
}

// write는 src를 dir/name에 새 파일로 쓰고 manifest에 적는다. 상한을 넘으면 오류다.
func (c *collector) write(dir, name string, m *Manifest, src io.Reader) (err error) {
	out, err := os.OpenFile(filepath.Join(dir, filepath.FromSlash(name)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	bound := min(c.limit.file, c.limit.run-c.total)
	hash := sha256.New()
	// 상한보다 한 바이트 더 읽어 넘었는지 본다.
	size, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(src, bound+1))
	if err != nil {
		return err
	}
	if size > bound {
		return fmt.Errorf("%s: 크기 상한(파일 %d, 실행 전체 %d바이트)을 넘음", name, c.limit.file, c.limit.run)
	}
	c.total += size
	m.Files = append(m.Files, File{Name: name, Size: size, SHA256: hex.EncodeToString(hash.Sum(nil))})
	return nil
}

func resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
