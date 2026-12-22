package judge

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const valid = `version: 1
tc: demo-order
ordered: false
events:
  - {method: POST, path: /api/cart, status: 201, event: cart.item_added}
screens:
  - {name: order-done, max_diff_ratio: 0}
`

func loadText(t *testing.T, name, text string) (Expectation, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadExpectation(path)
}

func TestLoadExpectation(t *testing.T) {
	t.Run("example", func(t *testing.T) {
		got, err := LoadExpectation("testdata/demo-order.yaml")
		if err != nil {
			t.Fatal(err)
		}
		want := Expectation{
			TC: "demo-order", Ordered: true,
			Events: []Event{
				{"POST", "/api/cart", 201, "cart.item_added"},
				{"POST", "/api/orders", 201, "order.submitted"},
			},
			Screens: []Screen{{"order-done", 0.01}},
			Digest:  got.Digest,
		}
		if !reflect.DeepEqual(got, want) || len(got.Digest) != 16 {
			t.Errorf("LoadExpectation() = %+v", got)
		}
	})
	t.Run("digest", func(t *testing.T) {
		got, err := loadText(t, "demo-order.yaml", valid)
		if err != nil {
			t.Fatal(err)
		}
		// printf '%s' "$valid" | shasum -a 256
		if got.Digest != "0a14349b457cc0b5" || got.Ordered {
			t.Errorf("Digest = %q, Ordered = %v", got.Digest, got.Ordered)
		}
	})
	t.Run("no_file", func(t *testing.T) {
		if _, err := LoadExpectation(filepath.Join(t.TempDir(), "none.yaml")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("err = %v", err)
		}
	})

	replace := func(old, new string) string {
		if !strings.Contains(valid, old) {
			t.Fatalf("%q가 없음", old)
		}
		return strings.Replace(valid, old, new, 1)
	}
	bad := map[string]string{
		"unknown_field":        valid + "extra: 1\n",
		"unknown_event_field":  replace("status: 201,", "status: 201, body: x,"),
		"unknown_screen_field": replace("max_diff_ratio: 0}", "max_diff_ratio: 0, max_diff: 1}"),
		"duplicate_key":        replace("ordered: false", "ordered: false\nordered: true"),
		"second_document":      valid + "---\n" + valid,
		"empty":                "",
		"no_version":           replace("version: 1\n", ""),
		"version_2":            replace("version: 1", "version: 2"),
		"tc_mismatch":          replace("tc: demo-order", "tc: demo-open"),
		"no_tc":                replace("tc: demo-order\n", ""),
		"no_ordered":           replace("ordered: false\n", ""),
		"no_events":            replace("  - {method: POST, path: /api/cart, status: 201, event: cart.item_added}\n", "  []\n"),
		"lower_method":         replace("method: POST", "method: post"),
		"no_method":            replace("method: POST, ", ""),
		"relative_path":        replace("path: /api/cart", "path: api/cart"),
		"query_path":           replace("path: /api/cart", "path: '/api/cart?a=1'"),
		"status_low":           replace("status: 201", "status: 99"),
		"status_high":          replace("status: 201", "status: 600"),
		"event_format":         replace("event: cart.item_added", "event: added"),
		"screen_name":          replace("name: order-done", "name: ../x"),
		"screen_duplicate":     valid + "  - {name: order-done, max_diff_ratio: 0.5}\n",
		"no_ratio":             replace(", max_diff_ratio: 0", ""),
		"ratio_one":            replace("max_diff_ratio: 0", "max_diff_ratio: 1"),
		"ratio_negative":       replace("max_diff_ratio: 0", "max_diff_ratio: -0.1"),
		"ratio_nan":            replace("max_diff_ratio: 0", "max_diff_ratio: .nan"),
	}
	for name, text := range bad {
		t.Run(name, func(t *testing.T) {
			if got, err := loadText(t, "demo-order.yaml", text); err == nil {
				t.Errorf("LoadExpectation() = %+v, want error", got)
			}
		})
	}
	t.Run("file_name_format", func(t *testing.T) {
		if _, err := loadText(t, "Demo.yaml", replace("tc: demo-order", "tc: Demo")); err == nil {
			t.Error("TC id 형식이 아닌 이름을 받음")
		}
	})
}
