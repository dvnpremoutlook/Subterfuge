package puzzle

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"

	"tidebound/arena"
	"tidebound/engine"
)

// SchemaVersion of puzzle records.
const SchemaVersion = 1

// Puzzle is one record. Input is everything a solver or the policy may
// use; Answer is the certificate (never shown to the policy).
type Puzzle struct {
	Schema     int     `json:"schema_version"`
	ID         string  `json:"id"`
	Collection string  `json:"collection"` // natural | enhanced | extreme | regression
	Family     string  `json:"family"`     // layered-assault, resource-efficient, restraint, hidden-counter, split-force, …
	Lineage    string  `json:"lineage"`    // source game or template: variants share it, so splits never separate them
	Split      string  `json:"split,omitempty"`
	Generator  string  `json:"generator"` // generator version and seed
	Input      Input   `json:"input"`
	Answer     *Answer `json:"answer,omitempty"`
	Hash       string  `json:"content_hash"`
}

// Input is the position and task.
type Input struct {
	Position  Position  `json:"position"`
	Actor     int       `json:"actor"`      // the seat to move
	ActorName string    `json:"actor_name"` // agent-N
	Objective Objective `json:"objective"`
	// Difficulty metadata (no answers).
	FriendlySpecs int      `json:"friendly_specs"` // eligible specialists across the involved sources
	EnemySpecs    int      `json:"enemy_specs"`    // visible defending specialists at the targets
	DistinctKinds int      `json:"distinct_kinds"`
	Kinds         []string `json:"kinds"`
	Orders        int      `json:"orders"` // launches the objective needs
	// Reachability: replay_verified (a real game position), plausible_only
	// (edited, passing the plausibility checks), stress_only (constructed).
	Reachability string `json:"reachability"`
	StateHash    string `json:"state_hash"`       // engine.StateHash of the rebuilt position
	ObsHash      string `json:"observation_hash"` // of the actor's observation
}

// Position says how to rebuild the game state: a recorded game replayed to
// hour Hour (natural), then Edits (enhanced), or a fixture builder
// (extreme/regression).
type Position struct {
	// Record is the game (filled from the puzzle file's .records.jsonl
	// sidecar, where each game is stored once under RecordRef, its content
	// hash).
	Record    *arena.GameRecord `json:"record,omitempty"`
	RecordRef string            `json:"record_ref,omitempty"`
	Hour      float64           `json:"hour,omitempty"`
	Edits     []Edit            `json:"edits,omitempty"`
	Fixture   *Fixture          `json:"fixture,omitempty"`
}

// Objective is what the actor is asked to do this check-in. It is a
// diagnostic task, never a training reward.
type Objective struct {
	Type    string  `json:"type"`    // capture: take every target; restraint: no acceptable capture exists, don't attack the target
	Sources []int   `json:"sources"` // where the eligible specialists are
	Targets []int   `json:"targets"`
	Horizon float64 `json:"horizon_h"`
	Note    string  `json:"note,omitempty"`
}

// Answer is the certificate: oracle results in both information modes, the
// accepted plans verified by engine continuation, and quality data.
type Answer struct {
	CertSeed int64         `json:"cert_seed"`         // random stream of the engine continuations (verify reuses it)
	Fights   []Fight       `json:"fights"`            // visible mode, one per target
	Certs    []Certificate `json:"certificates"`      // visible mode
	FullCert []Certificate `json:"full_certificates"` // full-state diagnostic
	// Accepted: shortlisted plans (one launch per target) that captured
	// every target in the engine continuation.
	Accepted []AcceptedPlan `json:"accepted"`
	// StaticOnly: shortlisted plans that win the static fight but failed
	// in the engine continuation (ships already under way, estimates).
	StaticOnly []AcceptedPlan `json:"static_only,omitempty"`
	// Feasible: some plan captured every target in the engine (accepted
	// plans exist). For a restraint puzzle, false even for an all-in launch.
	Feasible        bool               `json:"engine_feasible"`
	Counterfactuals [][]Counterfactual `json:"counterfactuals,omitempty"`
	Essential       [][]string         `json:"essential,omitempty"`
	KnifeEdge       bool               `json:"knife_edge"`
	// Joint (multi-order) search, if the objective has several targets.
	Joint *JointCert `json:"joint,omitempty"`
}

// AcceptedPlan is a plan with its engine check.
type AcceptedPlan struct {
	Launches []Launch     `json:"launches"`
	Tags     []string     `json:"tags"`
	Engine   Continuation `json:"engine"`
}

// Rebuild returns the puzzle's game state, ready for the actor to move.
func (p Puzzle) Rebuild() (*engine.Game, error) {
	pos := p.Input.Position
	var g *engine.Game
	switch {
	case pos.Record != nil:
		g = pos.Record.Rebuild(pos.Hour)
	case pos.Fixture != nil:
		var err error
		if g, _, err = pos.Fixture.Build(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%s: no position", p.ID)
	}
	if err := ApplyEdits(g, pos.Edits); err != nil {
		return nil, err
	}
	return g, nil
}

// seal fills the content hash (of everything but the hash and split; a
// game record counts by its reference).
func (p *Puzzle) seal() {
	if r := p.Input.Position.Record; r != nil {
		p.Input.Position.RecordRef = RecordHash(*r)
	}
	q := *p
	q.Hash, q.Split = "", ""
	q.Input.Position.Record = nil
	b, _ := json.Marshal(q)
	h := sha256.Sum256(b)
	p.Hash = hex.EncodeToString(h[:12])
}

// RecordHash is a game record's content hash.
func RecordHash(r arena.GameRecord) string {
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:12])
}

// Write writes puzzles as JSONL, and the game records they rebuild from,
// each once, to path+".records.jsonl".
func Write(path string, ps []Puzzle) error {
	recs := map[string]*arena.GameRecord{}
	var order []string
	for i := range ps {
		if r := ps[i].Input.Position.Record; r != nil {
			ref := RecordHash(*r)
			ps[i].Input.Position.RecordRef = ref
			if recs[ref] == nil {
				recs[ref] = r
				order = append(order, ref)
			}
		}
	}
	if len(order) > 0 {
		rf, err := os.Create(path + ".records.jsonl")
		if err != nil {
			return err
		}
		rw := bufio.NewWriter(rf)
		renc := json.NewEncoder(rw)
		for _, ref := range order {
			if err := renc.Encode(struct {
				Ref    string            `json:"ref"`
				Record *arena.GameRecord `json:"record"`
			}{ref, recs[ref]}); err != nil {
				rf.Close()
				return err
			}
		}
		if err := rw.Flush(); err != nil {
			rf.Close()
			return err
		}
		if err := rf.Close(); err != nil {
			return err
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, p := range ps {
		p.Input.Position.Record = nil // stored once in the sidecar
		if err := enc.Encode(p); err != nil {
			f.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Read loads a JSONL puzzle file and the game records it refers to.
func Read(path string) ([]Puzzle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ps, err := decode(f)
	if err != nil {
		return ps, err
	}
	recs := map[string]*arena.GameRecord{}
	if rf, err := os.Open(path + ".records.jsonl"); err == nil {
		defer rf.Close()
		dec := json.NewDecoder(bufio.NewReader(rf))
		for {
			var e struct {
				Ref    string            `json:"ref"`
				Record *arena.GameRecord `json:"record"`
			}
			if err := dec.Decode(&e); err == io.EOF {
				break
			} else if err != nil {
				return ps, err
			}
			if RecordHash(*e.Record) != e.Ref {
				return ps, fmt.Errorf("%s.records.jsonl: record %s is corrupt", path, e.Ref)
			}
			recs[e.Ref] = e.Record
		}
	}
	for i := range ps {
		pos := &ps[i].Input.Position
		if pos.RecordRef != "" && pos.Record == nil {
			if pos.Record = recs[pos.RecordRef]; pos.Record == nil {
				return ps, fmt.Errorf("%s: game record %s missing", ps[i].ID, pos.RecordRef)
			}
		}
	}
	return ps, nil
}

func decode(r io.Reader) ([]Puzzle, error) {
	dec := json.NewDecoder(r)
	var out []Puzzle
	for {
		var p Puzzle
		if err := dec.Decode(&p); err == io.EOF {
			return out, nil
		} else if err != nil {
			return out, err
		}
		out = append(out, p)
	}
}

// ReadRecords loads recorded games (JSONL of arena.GameRecord).
func ReadRecords(path string) ([]arena.GameRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := json.NewDecoder(bufio.NewReader(f))
	var out []arena.GameRecord
	for {
		var r arena.GameRecord
		if err := dec.Decode(&r); err == io.EOF {
			return out, nil
		} else if err != nil {
			return out, err
		}
		out = append(out, r)
	}
}

// AssignSplits puts every lineage wholly in one split by a hash of the
// lineage (dev 60%, validation 20%, locked test 20%), so variants of one
// source never cross splits, and returns the manifest.
func AssignSplits(ps []Puzzle) Manifest {
	m := Manifest{Splits: map[string][]string{}}
	for i := range ps {
		h := sha256.Sum256([]byte(ps[i].Lineage))
		switch b := int(h[0]) % 10; {
		case b < 6:
			ps[i].Split = "dev"
		case b < 8:
			ps[i].Split = "validation"
		default:
			ps[i].Split = "test"
		}
		m.Splits[ps[i].Split] = append(m.Splits[ps[i].Split], ps[i].ID+" "+ps[i].Hash)
	}
	for _, v := range m.Splits {
		sort.Strings(v)
	}
	return m
}

// Manifest locks a dataset: puzzle IDs and content hashes by split.
type Manifest struct {
	Splits map[string][]string `json:"splits"`
}
