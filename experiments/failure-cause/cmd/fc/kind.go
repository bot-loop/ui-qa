package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bot-loop/ui-qa/runner"
)

const (
	cluster  = "uiqa-failure-cause"
	node     = cluster + "-control-plane"
	podImage = "uiqa-failure-cause:1"
	podURL   = "http://127.0.0.1:20941"

	normalLimit = "128Mi"
	lowLimit    = "40Mi" // 제품이 평소에 쓰는 48MiB보다 낮음
	readyWait   = 20 * time.Second
)

const kindConfig = `kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    extraPortMappings:
      - {containerPort: 30080, hostPort: 20941, listenAddress: 127.0.0.1}
`

func command(ctx context.Context, stdin io.Reader, name string, args ...string) (string, error) {
	cmd := runner.Command(ctx, name, args...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// kubectl은 노드 안의 것을 쓴다. 사용자의 kubeconfig를 읽거나 바꾸지 않는다.
func kubectl(ctx context.Context, stdin io.Reader, args ...string) (string, error) {
	return command(ctx, stdin, "docker",
		append([]string{"exec", "-i", node, "kubectl", "--kubeconfig", "/etc/kubernetes/admin.conf"}, args...)...)
}

// up은 kind 결함을 만들 클러스터와 제품 이미지를 준비한다.
func up(ctx context.Context, stdout io.Writer) (err error) {
	dir, err := os.MkdirTemp("", cluster)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if _, err := command(ctx, strings.NewReader(kindConfig), "kind", "create", "cluster", "--name", cluster,
		"--config", "-", "--kubeconfig", filepath.Join(dir, "kubeconfig"), "--wait", "3m"); err != nil {
		return err
	}
	arch, err := command(ctx, nil, "docker", "info", "--format", "{{.Architecture}}")
	if err != nil {
		return err
	}
	goarch := map[string]string{"aarch64": "arm64", "arm64": "arm64", "x86_64": "amd64", "amd64": "amd64"}[strings.TrimSpace(arch)]
	if goarch == "" {
		return fmt.Errorf("모르는 아키텍처 %q", arch)
	}
	if _, err := command(ctx, nil, "env", "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+goarch,
		"go", "build", "-o", filepath.Join(dir, "shop"), "./experiments/failure-cause/cmd/fc"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"),
		[]byte("FROM scratch\nCOPY shop /shop\nENTRYPOINT [\"/shop\"]\n"), 0o644); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "docker", "build", "-q", "-t", podImage, dir); err != nil {
		return err
	}
	if _, err := command(ctx, nil, "kind", "load", "docker-image", podImage, "--name", cluster); err != nil {
		return err
	}
	service := `{"apiVersion":"v1","kind":"Service","metadata":{"name":"shop"},"spec":{"type":"NodePort",
"selector":{"app":"shop"},"ports":[{"port":80,"targetPort":8080,"nodePort":30080}]}}`
	if _, err := kubectl(ctx, strings.NewReader(service), "apply", "-f", "-"); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "준비됨:", cluster)
	return err
}

// down은 up이 만든 것만 지운다.
func down(ctx context.Context) error {
	_, clusterErr := command(ctx, nil, "kind", "delete", "cluster", "--name", cluster,
		"--kubeconfig", filepath.Join(os.TempDir(), cluster+"-kubeconfig"))
	_, imageErr := command(ctx, nil, "docker", "image", "rm", "-f", podImage)
	return errors.Join(clusterErr, imageErr)
}

func podManifest(s setup) ([]byte, error) {
	env, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	image, limit, cpu := podImage, normalLimit, "100m"
	switch s.Fault {
	case "pod-limit":
		limit = lowLimit
	case "pod-image":
		image = "registry.invalid/shop:1"
	case "pod-resources":
		cpu = "1000"
	}
	return json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": "shop", "labels": map[string]string{"app": "shop"}},
		"spec": map[string]any{
			"automountServiceAccountToken": false, "terminationGracePeriodSeconds": 0,
			"containers": []any{map[string]any{
				"name": "shop", "image": image, "imagePullPolicy": "IfNotPresent",
				"args":           []string{"app", "--addr", "0.0.0.0:8080", "--log", "-"},
				"env":            []any{map[string]string{"name": setupEnv, "value": string(env)}},
				"readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/healthz", "port": 8080}, "periodSeconds": 1},
				"resources": map[string]any{
					"requests": map[string]string{"cpu": cpu, "memory": lowLimit},
					"limits":   map[string]string{"memory": limit},
				},
			}},
		},
	})
}

// deploy는 제품 Pod을 새로 띄우고 준비되기를 잠시 기다린다. 준비되지 않아도 오류가 아니다.
func deploy(ctx context.Context, s setup) error {
	if err := undeploy(ctx); err != nil {
		return err
	}
	manifest, err := podManifest(s)
	if err != nil {
		return err
	}
	if _, err := kubectl(ctx, bytes.NewReader(manifest), "apply", "-f", "-"); err != nil {
		return err
	}
	_, _ = kubectl(ctx, nil, "wait", "--for=condition=Ready", "pod/shop", "--timeout", readyWait.String())
	return ctx.Err()
}

func undeploy(ctx context.Context) error {
	_, err := kubectl(ctx, nil, "delete", "pod", "shop", "--ignore-not-found", "--wait")
	return err
}

type terminatedState struct {
	Reason     string
	ExitCode   int
	FinishedAt time.Time
}

type podStatus struct {
	Spec struct {
		Containers []struct {
			Resources struct{ Limits map[string]string }
		}
	}
	Status struct {
		Conditions        []struct{ Type, Status, Reason, Message string }
		ContainerStatuses []struct {
			RestartCount int
			State        struct {
				Waiting    *struct{ Reason string }
				Terminated *terminatedState
			}
			LastState struct{ Terminated *terminatedState }
		}
	}
}

// facts는 Pod의 상태를 해석 없이 옮긴다.
func (p podStatus) facts(now time.Time) []observed {
	var out []observed
	for _, c := range p.Spec.Containers {
		if limit := c.Resources.Limits["memory"]; limit != "" {
			out = append(out, observed{now, "memory_limit", limit})
		}
	}
	for _, c := range p.Status.Conditions {
		if c.Type == "PodScheduled" && c.Status == "False" {
			out = append(out, observed{now, "pod_not_scheduled", c.Reason + ": " + c.Message})
		}
	}
	for _, c := range p.Status.ContainerStatuses {
		for _, t := range []*terminatedState{c.LastState.Terminated, c.State.Terminated} {
			if t != nil {
				out = append(out, observed{t.FinishedAt, "container_terminated", fmt.Sprintf("%s, exit code %d", t.Reason, t.ExitCode)})
			}
		}
		if c.State.Waiting != nil {
			out = append(out, observed{now, "container_waiting", c.State.Waiting.Reason})
		}
		if c.RestartCount > 0 {
			out = append(out, observed{now, "container_restarts", fmt.Sprint(c.RestartCount)})
		}
	}
	return out
}

// podEvidence는 Pod의 상태와 서버 로그를 모은다. 로그는 logPath에 쓴다.
func podEvidence(ctx context.Context, logPath string) ([]observed, error) {
	raw, err := kubectl(ctx, nil, "get", "pod", "shop", "-o", "json")
	if err != nil {
		return nil, err
	}
	var p podStatus
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, err
	}
	var lines strings.Builder
	// 다시 시작한 컨테이너의 앞 로그가 없거나 뜨지 못한 Pod이면 오류가 난다. 없는 로그로 본다.
	for _, args := range [][]string{{"logs", "shop", "--previous"}, {"logs", "shop"}} {
		text, err := kubectl(ctx, nil, args...)
		if err != nil {
			continue
		}
		for line := range strings.Lines(text) {
			// 준비 확인 요청과, 뜨지 못한 서버가 남긴 글은 이 테스트의 로그가 아니다.
			if strings.HasPrefix(line, "{") && !strings.Contains(line, `"/healthz"`) {
				lines.WriteString(line)
			}
		}
	}
	return p.facts(time.Now().UTC()), os.WriteFile(logPath, []byte(lines.String()), 0o644)
}
