package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunServesAndStops(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "_raw", "server.jsonl")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pr, pw := io.Pipe()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"--addr", "127.0.0.1:0", "--log", logPath}, pw, &stderr)
		_ = pw.Close()
	}()
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil {
		t.Fatalf("첫 줄 없음: %v, code %d, stderr %s", err, <-done, &stderr)
	}
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), "listening ")
	if !ok || !strings.HasPrefix(addr, "127.0.0.1:") || strings.HasSuffix(addr, ":0") {
		t.Fatalf("첫 줄 = %q", line)
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	cancel()
	select {
	case code := <-done:
		if code != exitOK {
			t.Fatalf("code = %d, stderr %s", code, &stderr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("종료하지 않음")
	}
	b, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(b), `"event":"health.checked"`) {
		t.Fatalf("log = %q, err = %v", b, err)
	}
}

// stopped는 이미 끝난 context다. 거부해야 하는 실행이 서버를 띄워도 테스트가 멈추지 않는다.
func stopped(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	return ctx
}

func TestRunRejectsExistingLog(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "server.jsonl")
	if err := os.WriteFile(logPath, []byte("previous\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(stopped(t), []string{"--addr", "127.0.0.1:0", "--log", logPath}, &stdout, &stderr)
	if code != exitFail || stdout.Len() != 0 {
		t.Errorf("code = %d, stdout = %q", code, &stdout)
	}
	if b, err := os.ReadFile(logPath); err != nil || string(b) != "previous\n" {
		t.Errorf("log = %q, err = %v", b, err)
	}
}

func TestRunBusyPortLeavesNoLog(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	logPath := filepath.Join(t.TempDir(), "server.jsonl")
	var stderr bytes.Buffer
	code := run(stopped(t), []string{"--addr", ln.Addr().String(), "--log", logPath}, io.Discard, &stderr)
	if code != exitFail {
		t.Errorf("code = %d, stderr %s", code, &stderr)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Errorf("로그 파일이 남음: %v", err)
	}
}

func TestRunUsage(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "server.jsonl")
	for name, args := range map[string][]string{
		"no args":        nil,
		"no addr":        {"--log", logPath},
		"no log":         {"--addr", "127.0.0.1:0"},
		"unknown flag":   {"--nope"},
		"positional":     {"--addr", "127.0.0.1:0", "--log", logPath, "extra"},
		"all interfaces": {"--addr", "0.0.0.0:0", "--log", logPath},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(stopped(t), args, io.Discard, &stderr); code != exitUsage || stderr.Len() == 0 {
				t.Errorf("code = %d, stderr = %q", code, &stderr)
			}
			if _, err := os.Stat(logPath); !os.IsNotExist(err) {
				t.Errorf("로그 파일이 생김: %v", err)
			}
		})
	}
}
