package guard

import "testing"

func TestCheckRepairNoChange(t *testing.T) {
	files := Files{"e2e/tests/a.spec.ts": []byte("a;\n")}
	r, err := CheckRepair(t.Context(), files, files)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "violations", r.Violations, []string{})
	equal(t, "selectors", r.Selectors, []string{})
}
