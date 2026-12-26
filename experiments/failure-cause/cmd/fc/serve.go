package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	failurecause "github.com/bot-loop/ui-qa/experiments/failure-cause"
)

// setup은 실행 하나에 넣을 결함이다. 환경 변수로 넘기고 증거에는 넣지 않는다.
type setup struct {
	Defect   string             `json:"defect,omitempty"` // 제품 버그
	Fault    string             `json:"fault,omitempty"`  // 인프라 장애
	Point    failurecause.Point `json:"point"`
	Status   int                `json:"status,omitempty"`
	Facts    string             `json:"facts,omitempty"`    // 관찰한 사실을 쓰는 파일
	Upstream string             `json:"upstream,omitempty"` // 비면 제품을 이 컴퓨터에서 띄움
}

const setupEnv = "FC_SETUP"

func readSetup() (setup, error) {
	var s setup
	err := json.Unmarshal([]byte(os.Getenv(setupEnv)), &s)
	if err != nil {
		err = fmt.Errorf("%s: %w", setupEnv, err)
	}
	return s, err
}

// observed는 파일에 쓰는 사실이다. 테스트가 시작된 시각은 나중에 알 수 있어 절대 시각을 쓴다.
type observed struct {
	Time   time.Time `json:"time"`
	What   string    `json:"what"`
	Detail string    `json:"detail"`
}

func appendJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Close())
}

// serveApp은 데모 상점을 띄운다. logPath가 -면 표준 출력에 로그를 쓴다(Pod).
func serveApp(ctx context.Context, addr, logPath string, stdout io.Writer) (err error) {
	s, err := readSetup()
	if err != nil {
		return err
	}
	if s.Defect == "pod-config" {
		return errors.New("설정 cart_limit을 읽지 못함")
	}
	log := stdout
	if logPath != "-" {
		if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		log = f
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	if logPath != "-" {
		if _, err := fmt.Fprintf(stdout, "listening %s\n", ln.Addr()); err != nil {
			return errors.Join(err, ln.Close())
		}
	}
	srv := &http.Server{Handler: failurecause.App(log, s.Defect, s.Point, s.Status, os.Exit), ReadHeaderTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// serveFront는 Playwright가 데모 서버 대신 부르는 명령이다. 제품 프로세스가 끝나면 듣기를 그만두어
// 브라우저가 연결 거부를 보게 한다.
func serveFront(ctx context.Context, addr, logPath string) error {
	s, err := readSetup()
	if err != nil {
		return err
	}
	upstream := s.Upstream
	exited := make(chan string, 1)
	kill := func() {}
	if upstream == "" {
		var cmd *exec.Cmd
		if upstream, cmd, err = startApp(ctx, logPath); err != nil {
			return err
		}
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait() // 끝난 모양은 ProcessState에 있음
			exited <- cmd.ProcessState.String()
			close(done)
		}()
		var once sync.Once
		kill = func() {
			once.Do(func() { _ = cmd.Process.Kill() })
			<-done
		}
	}
	target, err := url.Parse(upstream)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: failurecause.Front(target, s.Fault, s.Point, s.Status, kill), ReadHeaderTimeout: 5 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		return srv.Close()
	case state := <-exited:
		err := appendJSON(s.Facts, observed{time.Now().UTC(), "server_process_exited", state})
		if err := errors.Join(err, srv.Close()); err != nil {
			return err
		}
		// 이 명령까지 끝나면 Playwright가 서버를 띄우지 못한 실행으로 본다.
		<-ctx.Done()
		return nil
	}
}

// startApp은 자기 자신을 제품 프로세스로 띄우고 주소를 돌려준다.
func startApp(ctx context.Context, logPath string) (string, *exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return "", nil, err
	}
	cmd := exec.CommandContext(ctx, self, "app", "--addr", "127.0.0.1:0", "--log", logPath)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, err
	}
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	address, ok := strings.CutPrefix(strings.TrimSpace(line), "listening ")
	if err != nil || !ok {
		return "", nil, errors.Join(errors.New("제품이 뜨지 않음"), err, cmd.Process.Kill(), cmd.Wait())
	}
	return "http://" + address, cmd, nil
}
