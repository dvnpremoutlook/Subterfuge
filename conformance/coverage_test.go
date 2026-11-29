package conformance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"tidebound/engine"
	"tidebound/spec"
)

var (
	coversRe = regexp.MustCompile(`//\s*covers:\s*([R0-9A-Z_,\- ]+)`)
	ruleRe   = regexp.MustCompile(`^R-[A-Z]+-[A-Z0-9_]+$`)
)

// TestRuleCoverage fails when a rule in spec/rules.md has no scenario and no
// Go test marked "// covers: R-...", or when a test cites an unknown rule.
func TestRuleCoverage(t *testing.T) {
	defined := map[string]bool{}
	for _, id := range spec.RuleIDs() {
		defined[id] = true
	}
	if len(defined) == 0 {
		t.Fatal("no rules parsed from rules.md")
	}
	covered := map[string]string{}
	for name, sc := range loadScenarios(t) {
		for _, r := range sc.Rules {
			if !defined[r] {
				t.Errorf("%s cites unknown rule %s", name, r)
			}
			covered[r] = name
		}
	}
	_ = filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, m := range coversRe.FindAllStringSubmatch(string(b), -1) {
			for _, r := range strings.FieldsFunc(m[1], func(c rune) bool { return c == ',' || c == ' ' }) {
				if !ruleRe.MatchString(r) {
					continue
				}
				if !defined[r] {
					t.Errorf("%s cites unknown rule %s", path, r)
				}
				covered[r] = path
			}
		}
		return nil
	})
	for id := range defined {
		if covered[id] == "" {
			t.Errorf("rule %s has no scenario or test", id)
		}
	}
}

// TestRosterMatchesRules checks every specialist has a rule and vice versa.
func TestRosterMatchesRules(t *testing.T) {
	defined := map[string]bool{}
	for _, id := range spec.RuleIDs() {
		if strings.HasPrefix(id, "R-SPEC-") && id != "R-SPEC-0" {
			defined[id] = true
		}
	}
	for _, d := range spec.Specialists() {
		if !defined[d.RuleID()] {
			t.Errorf("specialist %s has no rule %s", d.ID, d.RuleID())
		}
		if _, ok := engine.Def(d.ID); !ok {
			t.Errorf("engine does not know specialist %s", d.ID)
		}
		delete(defined, d.RuleID())
	}
	for id := range defined {
		t.Errorf("rule %s has no specialist in specialists.json", id)
	}
}
