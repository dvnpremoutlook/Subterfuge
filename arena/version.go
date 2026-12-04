package arena

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime/debug"

	"tidebound/learner"
)

// BuildRevision is the version-control revision this binary was built from,
// with "+dirty" when the tree had changes, or "unknown": `go build` stamps
// it, `go run` and tests don't.
func BuildRevision() string {
	rev, dirty := "unknown", false
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
	}
	if dirty && rev != "unknown" {
		rev += "+dirty"
	}
	return rev
}

// Hash fingerprints a lineup's networks (every agent's tactics and
// diplomacy weights), to pin what a benchmark played.
func (l Lineup) Hash() string {
	h := sha256.New()
	for _, a := range AgentNames() {
		p := l.n[a]
		for _, n := range []*learner.Net{p.tac, p.dip} {
			b, _ := json.Marshal(n)
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
