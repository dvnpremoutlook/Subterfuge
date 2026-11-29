// Package spec embeds the game specification: the numbered rules, the
// specialist roster and the conformance scenarios. The engine reads the
// roster from here, so specialist numbers live in the spec, not in code.
package spec

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

//go:embed rules.md specialists.json scenarios/*.json
var files embed.FS

// SpecialistDef is one entry of specialists.json.
type SpecialistDef struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Role     string             `json:"role"`
	Hireable bool               `json:"hireable"`
	Priority int                `json:"priority"`
	Scope    string             `json:"scope"`
	Summary  string             `json:"summary"`
	Params   map[string]float64 `json:"params"`
}

// RuleID returns the rule that defines this specialist, e.g. R-SPEC-GUNNER.
func (d SpecialistDef) RuleID() string { return "R-SPEC-" + strings.ToUpper(d.ID) }

// Param returns a parameter and panics if it is missing, so a typo in the
// spec fails loudly instead of silently reading 0.
func (d SpecialistDef) Param(key string) float64 {
	v, ok := d.Params[key]
	if !ok {
		panic(fmt.Sprintf("specialist %q has no param %q", d.ID, key))
	}
	return v
}

var roster []SpecialistDef

func init() {
	raw, err := files.ReadFile("specialists.json")
	if err != nil {
		panic(err)
	}
	var doc struct {
		Specialists []SpecialistDef `json:"specialists"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic(fmt.Sprintf("specialists.json: %v", err))
	}
	roster = doc.Specialists
}

// Specialists returns the roster in file order.
func Specialists() []SpecialistDef { return append([]SpecialistDef(nil), roster...) }

// RulesMarkdown returns rules.md.
func RulesMarkdown() string {
	b, _ := files.ReadFile("rules.md")
	return string(b)
}

var ruleDef = regexp.MustCompile(`(?m)^\s*-\s+\*\*(R-[A-Z]+-[A-Z0-9_]+)\*\*`)

// RuleIDs returns every rule ID defined in rules.md, sorted.
func RuleIDs() []string {
	var ids []string
	for _, m := range ruleDef.FindAllStringSubmatch(RulesMarkdown(), -1) {
		ids = append(ids, m[1])
	}
	sort.Strings(ids)
	return ids
}

// ScenarioFiles returns the raw JSON of every scenario, keyed by file name.
func ScenarioFiles() map[string][]byte {
	out := map[string][]byte{}
	entries, _ := fs.ReadDir(files, "scenarios")
	for _, e := range entries {
		b, _ := files.ReadFile("scenarios/" + e.Name())
		out[e.Name()] = b
	}
	return out
}
