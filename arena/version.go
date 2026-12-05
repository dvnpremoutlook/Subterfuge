package arena

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime/debug"

	"tidebound/learner"
)

// BuildCommit, set at build time (-ldflags "-X
// tidebound/arena.BuildCommit=<commit>"), names the commit when the binary
// carries no version-control stamp (e.g. built from a temporary worktree).
var BuildCommit string

// BuildRevision is the version-control revision this binary was built from,
// with "+dirty" when the tree had changes, or BuildCommit with "(ldflags)",
// or "unknown": `go build` stamps it, `go run` and tests don't.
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
	if rev == "unknown" && BuildCommit != "" {
		rev = BuildCommit + " (ldflags)"
	}
	return rev
}

// WeightsHash fingerprints a lineup's weights alone (not the version or
// game counts a restore renumbers), to check two lineups are the same
// networks.
func (l Lineup) WeightsHash() string {
	h := sha256.New()
	for _, a := range AgentNames() {
		p := l.n[a]
		for _, n := range []*learner.Net{p.tac, p.dip} {
			c := *n
			c.Version, c.Games = 0, 0
			b, _ := json.Marshal(&c)
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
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
