// Package phaselog is a resumable multi-phase operation ("run, prove, cut over") as a state
// machine with a record: the phases in order, what each needs to have passed before it may
// start, the record of every run of every phase with its exit code, its evidence and the reason
// for any skipped check, and the check of that record against what is live.
//
// A tool declares the Machine once. Before a phase acts it asks CanEnter; after it acts it adds
// a Step. Where the operation is, what runs next and what back undoes are all read from the
// record, so a run that failed, paused or was typed one phase at a time continues where it
// stopped. Store keeps the record on disk, crash-safe and locked against a second process.
//
// Rules it encodes:
//
//   - A Need is met only by the phase's newest run, passed and not undone since; a newer
//     failure outweighs an older pass.
//   - A Need with Within also wants the pass to be recent; a pass stamped more than a couple
//     of minutes in the future (clock skew) does not count as recent.
//   - A skipped check is recorded with its reason, moves the run on, and is never a pass.
//
// This is a workflow ledger, not progress output: drawing the phases is the ui package's job.
//
//	m := phaselog.Machine{Kind: "migrate", Phases: []phaselog.Phase{
//		{Name: "run", Undoable: true},
//		{Name: "prove", Needs: []phaselog.Need{{Phase: "run"}}},
//		{Name: "cutover", Needs: []phaselog.Need{{Phase: "prove", Within: 2 * time.Hour}}, Undoable: true},
//	}}
//	if err := m.CanEnter(rec, "cutover", time.Now()); err != nil { ... }
//	rec.Add(phaselog.Step{Phase: "cutover", At: time.Now(), Exit: code, Evidence: ev})
//
// It knows nothing of what a phase does: the tool's own checks of the live world stay in the
// tool, and come back here only as Facts, for Drift to compare with the record.
package phaselog

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Need is a phase that must have passed, its newest run and not undone since, before another
// may start. Within, when set, is how recent that pass must be: something proven hours ago may
// have changed since.
type Need struct {
	Phase  string        `json:"phase"`
	Within time.Duration `json:"within,omitempty"`
}

// clockSkew is how far in the future a step may be stamped and still count, for two machines'
// clocks that disagree by a little.
const clockSkew = 2 * time.Minute

// Phase is one step of the machine. Undoable says back may undo it.
type Phase struct {
	Name     string `json:"name"`
	Needs    []Need `json:"needs,omitempty"`
	Undoable bool   `json:"undoable,omitempty"`
}

// Machine is the phases of one kind of run, in the order they run.
type Machine struct {
	Kind   string  `json:"kind"`
	Phases []Phase `json:"phases"`
}

// Step is one run of a phase, forward or back. Exit 0 is a pass. Reason is why a check was
// skipped, Evidence what the phase proved, both kept for the record's reader.
//
// A step with Exit SkipExit, made by Skip, is the phase passed over on purpose, with its Reason:
// it is not a pass, so Passed and Drift do not count it, but the run moves past it, so Done,
// Next and Last do, and a Need on it is met. It is an exit code rather than a field so the
// record and its JSON keep their shape, and a reader that does not know about skips reads one
// as a failed run and stops there, never as a pass. Not -1 either, which os/exec reports for a
// process killed by a signal.
type Step struct {
	Phase    string            `json:"phase"`
	Back     bool              `json:"back,omitempty"`
	At       time.Time         `json:"at"`
	Exit     int               `json:"exit"`
	Reason   string            `json:"reason,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}

// SkipExit is the exit a skipped step is recorded with. Not 0, so no reader takes a skip for a
// pass, and not -1, which os/exec gives a process a signal ended.
const SkipExit = -2

// Skip is the step that records phase as skipped at at, for reason.
func Skip(phase string, at time.Time, reason string) Step {
	return Step{Phase: phase, At: at, Exit: SkipExit, Reason: reason}
}

// Skipped reports whether the step is a skip.
func (s Step) Skipped() bool { return !s.Back && s.Exit == SkipExit }

// Record is the steps of one run, oldest first.
type Record struct {
	Steps []Step `json:"steps"`
}

// Add appends a step.
func (r *Record) Add(s Step) { r.Steps = append(r.Steps, s) }

// SkippedStep is the newest run of phase when it was a skip and nothing undid it since.
func (r Record) SkippedStep(phase string) (Step, bool) {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		s := r.Steps[i]
		if s.Phase != phase {
			continue
		}
		if s.Back || !s.Skipped() {
			return Step{}, false
		}
		return s, true
	}
	return Step{}, false
}

// settled is the newest run of phase when it passed or was skipped, and nothing undid it.
func (r Record) settled(phase string) (Step, bool) {
	if s, ok := r.Passed(phase); ok {
		return s, true
	}
	return r.SkippedStep(phase)
}

// Passed is the newest run of phase when it passed and nothing undid it since. A newer run
// that failed outweighs an older pass: the phase does not hold now.
func (r Record) Passed(phase string) (Step, bool) {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		s := r.Steps[i]
		if s.Phase != phase {
			continue
		}
		if s.Back || s.Exit != 0 {
			return Step{}, false
		}
		return s, true
	}
	return Step{}, false
}

// Ran reports whether phase was ever run, passed or not. A skip is not a run.
func (r Record) Ran(phase string) bool {
	for _, s := range r.Steps {
		if s.Phase == phase && !s.Back && !s.Skipped() {
			return true
		}
	}
	return false
}

// Names is the phases in order.
func (m Machine) Names() []string {
	out := make([]string, len(m.Phases))
	for i, p := range m.Phases {
		out[i] = p.Name
	}
	return out
}

// Phase is the named phase, or false.
func (m Machine) Phase(name string) (Phase, bool) {
	for _, p := range m.Phases {
		if p.Name == name {
			return p, true
		}
	}
	return Phase{}, false
}

// Done is the phases that hold or were skipped, in order, up to the first that neither holds
// nor was skipped: where the run is.
func (m Machine) Done(r Record) []string {
	var out []string
	for _, p := range m.Phases {
		if _, ok := r.settled(p.Name); !ok {
			break
		}
		out = append(out, p.Name)
	}
	return out
}

// Next is the first phase that does not hold and was not skipped, or "" when every phase is
// done.
func (m Machine) Next(r Record) string {
	d := m.Done(r)
	if len(d) >= len(m.Phases) {
		return ""
	}
	return m.Phases[len(d)].Name
}

// Last is the last phase that holds, the one back undoes, or "". A skipped phase left nothing
// to undo, so Last passes over it to the phase before.
func (m Machine) Last(r Record) string {
	d := m.Done(r)
	for i := len(d) - 1; i >= 0; i-- {
		if _, ok := r.Passed(d[i]); ok {
			return d[i]
		}
	}
	return ""
}

// Complete reports whether every phase holds.
func (m Machine) Complete(r Record) bool { return m.Next(r) == "" }

// NotReady is CanEnter's refusal: the phase, and each need it is missing, in plain words.
type NotReady struct {
	Kind    string
	Phase   string
	Missing []string
}

func (e *NotReady) Error() string {
	return fmt.Sprintf("%s %s cannot start: %s", e.Kind, e.Phase, strings.Join(e.Missing, "; "))
}

// CanEnter is nil when phase may start now: it is a phase of the machine and every need holds
// on the record, recently enough. Otherwise a *NotReady names each need missing. A need that
// was skipped, its newest run a Skip, is met: the skip is the record that it was passed over
// on purpose, and Within still bounds how long ago.
//
// A pass stamped later than now by more than clockSkew is not recent: it comes from a clock
// that was wrong, a record written on another machine or edited by hand, and a negative age
// would otherwise satisfy any Within for ever.
func (m Machine) CanEnter(r Record, phase string, now time.Time) error {
	p, ok := m.Phase(phase)
	if !ok {
		return fmt.Errorf("%s has no phase %q: its phases are %s", m.Kind, phase, strings.Join(m.Names(), ", "))
	}
	var missing []string
	for _, n := range p.Needs {
		st, ok := r.settled(n.Phase)
		switch {
		case !ok && r.Ran(n.Phase):
			missing = append(missing, n.Phase+" did not pass on its last run")
		case !ok:
			missing = append(missing, n.Phase+" has not passed")
		case n.Within > 0 && st.At.Sub(now) > clockSkew:
			missing = append(missing, fmt.Sprintf("%s is stamped %s in the future, so how recent it is cannot be told: run it again", n.Phase, st.At.Sub(now).Round(time.Minute)))
		case n.Within > 0 && now.Sub(st.At) > n.Within:
			missing = append(missing, fmt.Sprintf("%s passed %s ago, more than %s: run it again", n.Phase, now.Sub(st.At).Round(time.Minute), n.Within))
		}
	}
	if len(missing) > 0 {
		return &NotReady{Kind: m.Kind, Phase: phase, Missing: missing}
	}
	return nil
}

// CanUndo is the phase back would undo now, or why there is none: nothing holds yet, or the
// last phase that holds cannot be undone.
func (m Machine) CanUndo(r Record) (string, error) {
	last := m.Last(r)
	if last == "" {
		return "", fmt.Errorf("nothing of the %s has run yet", m.Kind)
	}
	if p, _ := m.Phase(last); !p.Undoable {
		return "", fmt.Errorf("%s cannot be undone", last)
	}
	return last, nil
}

// Fact is what the live world says about one phase's effect: Holds when it is in place.
// Detail is the reading, for the reader of a drift.
type Fact struct {
	Phase  string `json:"phase"`
	Holds  bool   `json:"holds"`
	Detail string `json:"detail,omitempty"`
}

// Drift is a phase whose record and live world disagree.
type Drift struct {
	Phase  string `json:"phase"`
	Record bool   `json:"record"`
	Live   bool   `json:"live"`
	Detail string `json:"detail,omitempty"`
}

func (d Drift) String() string {
	say := map[bool]string{true: "holds", false: "does not hold"}
	s := fmt.Sprintf("%s %s on the record but %s live", d.Phase, say[d.Record], say[d.Live])
	if d.Detail != "" {
		s += ": " + d.Detail
	}
	return s
}

// Drift compares the record with the facts, phase by phase, for the phases before upTo, or
// every phase when upTo is "". A phase with no fact is not compared: some effects, a prove,
// leave nothing live to read.
func (m Machine) Drift(r Record, facts []Fact, upTo string) []Drift {
	byPhase := map[string]Fact{}
	for _, f := range facts {
		byPhase[f.Phase] = f
	}
	var out []Drift
	for _, p := range m.Phases {
		if p.Name == upTo {
			break
		}
		f, ok := byPhase[p.Name]
		if !ok {
			continue
		}
		_, held := r.Passed(p.Name)
		if held != f.Holds {
			out = append(out, Drift{Phase: p.Name, Record: held, Live: f.Holds, Detail: f.Detail})
		}
	}
	return out
}

// Adopt is the steps that make a record agree with the facts: a pass, at, for every phase the
// live world shows in place that the record does not, and a back for every phase the record
// holds that the live world does not. Each carries why. A phase with no fact is left as it is.
func (m Machine) Adopt(r Record, facts []Fact, at time.Time) []Step {
	var out []Step
	for _, d := range m.Drift(r, facts, "") {
		s := Step{Phase: d.Phase, At: at, Evidence: map[string]string{"adopted": "from the live state: " + d.Detail}}
		if !d.Live {
			s.Back = true
		}
		out = append(out, s)
	}
	return out
}

// Text is the record as plain lines for a ticket or a log: one line per step with its time and
// result, its skipped check and its evidence beneath it. Nothing a markdown conversion mangles.
func (r Record) Text() string {
	var b strings.Builder
	for _, s := range r.Steps {
		verb := s.Phase
		if s.Back {
			verb = "back from " + s.Phase
		}
		res := "done"
		switch {
		case s.Skipped():
			res = "skipped"
		case s.Exit != 0:
			res = fmt.Sprintf("failed, exit %d", s.Exit)
		}
		fmt.Fprintf(&b, "- %s %s: %s\n", s.At.Format("15:04"), verb, res)
		if s.Reason != "" && s.Skipped() {
			fmt.Fprintf(&b, "    why: %s\n", s.Reason)
		} else if s.Reason != "" {
			fmt.Fprintf(&b, "    skipped a check: %s\n", s.Reason)
		}
		for _, l := range EvidenceLines(s.Evidence) {
			fmt.Fprintf(&b, "    %s\n", l)
		}
	}
	return b.String()
}

// EvidenceLines is evidence as sorted "key: value" lines.
func EvidenceLines(ev map[string]string) []string {
	keys := make([]string, 0, len(ev))
	for k := range ev {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+": "+ev[k])
	}
	return out
}
