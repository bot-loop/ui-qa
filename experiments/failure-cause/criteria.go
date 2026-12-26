package failurecause

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Criteria는 사람이 실행 전에 정하는 값이다.
type Criteria struct {
	Decided       bool     `yaml:"decided"`
	MaxMiss       *float64 `yaml:"max_product_miss"`
	MaxBlock      *float64 `yaml:"max_false_block"`
	Model         string   `yaml:"model"`
	JudgeCommand  []string `yaml:"judge_command"`
	JudgeEnv      []string `yaml:"judge_env"` // 모델 명령에 더 넘길 환경 변수 이름. 비워도 됨
	MaxCalls      int      `yaml:"max_calls"`
	Expect        string   `yaml:"expect"`
	PerCause      int      `yaml:"per_cause"`
	Seed          uint64   `yaml:"seed"`
	Repeats       int      `yaml:"repeats"`
	VersionReruns int      `yaml:"version_reruns"`
}

// ErrUndecided는 사람이 아직 기준을 정하지 않은 것이다.
var ErrUndecided = errors.New("실험 기준을 아직 정하지 않음")

// LoadCriteria는 기준 파일을 읽는다. 정하지 않은 값이 하나라도 있으면 ErrUndecided다.
func LoadCriteria(path string) (Criteria, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Criteria{}, err
	}
	var c Criteria
	if err := yaml.Load(data, &c, yaml.WithKnownFields()); err != nil {
		return Criteria{}, fmt.Errorf("%s: %w", path, err)
	}
	var missing []string
	check := func(ok bool, name string) {
		if !ok {
			missing = append(missing, name)
		}
	}
	ratio := func(p *float64) bool { return p != nil && *p >= 0 && *p <= 1 }
	check(c.Decided, "decided")
	check(ratio(c.MaxMiss), "max_product_miss")
	check(ratio(c.MaxBlock), "max_false_block")
	check(c.Model != "", "model")
	check(len(c.JudgeCommand) > 0, "judge_command")
	check(c.MaxCalls > 0, "max_calls")
	check(c.Expect != "", "expect")
	check(c.PerCause >= 60, "per_cause(60 이상)")
	check(c.Repeats > 0, "repeats")
	check(c.VersionReruns > 0, "version_reruns")
	if len(missing) > 0 {
		return Criteria{}, fmt.Errorf("%w: %s", ErrUndecided, strings.Join(missing, ", "))
	}
	return c, nil
}
