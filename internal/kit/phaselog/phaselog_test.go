package phaselog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)

func sw() Machine {
	return Machine{Kind: "migrate", Phases: []Phase{
		{Name: "run", Undoable: true},
		{Name: "prove", Needs: []Need{{Phase: "run"}}, Undoable: true},
		{Name: "cutover", Needs: []Need{{Phase: "prove", Within: 2 * time.Hour}}, Undoable: true},
		{Name: "retire", Needs: []Need{{Phase: "cutover"}}, Undoable: true},
		{Name: "delete", Needs: []Need{{Phase: "retire"}}},
	}}
}

func rec(steps ...Step) Record { return Record{Steps: steps} }
func pass(p string) Step       { return Step{Phase: p, At: t0} }
func fail(p string) Step       { return Step{Phase: p, At: t0, Exit: 1} }
func back(p string) Step       { return Step{Phase: p, At: t0, Back: true} }

// Every phase from every point of the run: a phase may start exactly when each of its needs
// passed on its newest run, recently enough, and not otherwise.
func TestCanEnterFromEveryState(t *testing.T) {
	m := sw()
	names := m.Names()
	for done := 0; done <= len(names); done++ {
		var r Record
		for _, n := range names[:done] {
			r.Add(pass(n))
		}
		for i, p := range names {
			err := m.CanEnter(r, p, t0.Add(time.Minute))
			want := i <= done
			if (err == nil) != want {
				t.Errorf("done %v, enter %s: err %v, want allowed=%v", names[:done], p, err, want)
			}
			var nr *NotReady
			if err != nil && !errors.As(err, &nr) {
				t.Errorf("a refusal is a *NotReady: %T", err)
			}
		}
	}
}

func TestNeedsMustBeFresh(t *testing.T) {
	m := sw()
	r := rec(pass("run"), pass("prove"))
	if err := m.CanEnter(r, "cutover", t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	err := m.CanEnter(r, "cutover", t0.Add(3*time.Hour))
	if err == nil || !strings.Contains(err.Error(), "run it again") {
		t.Fatalf("a stale prove is not a prove: %v", err)
	}
}

// A newer failed run outweighs an older pass, so the run goes back to that phase rather than
// on to the next one: no loop of a later phase refusing for ever.
func TestAFailedRerunIsWhereTheRunIs(t *testing.T) {
	m := sw()
	r := rec(pass("run"), pass("prove"), fail("prove"))
	if got := m.Next(r); got != "prove" {
		t.Fatalf("next %s, want prove", got)
	}
	err := m.CanEnter(r, "cutover", t0)
	if err == nil || !strings.Contains(err.Error(), "did not pass on its last run") {
		t.Fatalf("cutover after a failed prove: %v", err)
	}
	r.Add(pass("prove"))
	if got := m.Next(r); got != "cutover" {
		t.Fatalf("next %s, want cutover", got)
	}
}

func TestBackUndoesTheLastAndOnlyUndoable(t *testing.T) {
	m := sw()
	r := rec(pass("run"), pass("prove"), pass("cutover"))
	if p, err := m.CanUndo(r); err != nil || p != "cutover" {
		t.Fatalf("undo %s %v", p, err)
	}
	r.Add(back("cutover"))
	if got := m.Next(r); got != "cutover" {
		t.Errorf("after back from cutover, next %s", got)
	}
	if got := m.Done(r); !reflect.DeepEqual(got, []string{"run", "prove"}) {
		t.Errorf("done %v", got)
	}
	for _, p := range []string{"cutover", "retire", "delete"} {
		r.Add(pass(p))
	}
	if _, err := m.CanUndo(r); err == nil {
		t.Error("delete cannot be undone")
	}
	if !m.Complete(r) {
		t.Error("every phase holds")
	}
	if _, err := m.CanUndo(Record{}); err == nil {
		t.Error("nothing to undo before anything ran")
	}
}

func TestUnknownPhaseIsRefused(t *testing.T) {
	if err := sw().CanEnter(Record{}, "publish", t0); err == nil || !strings.Contains(err.Error(), "run, prove, cutover") {
		t.Fatalf("%v", err)
	}
}

// Drift is a phase the record and the live world disagree on, before the phase asked; a phase
// with no fact is not compared. Adopt is the steps that make the record agree.
func TestDriftAndAdopt(t *testing.T) {
	m := sw()
	r := rec(pass("run"), pass("prove"))
	facts := []Fact{{Phase: "run", Holds: true}, {Phase: "cutover", Holds: true, Detail: "the new store serves reads"}, {Phase: "retire", Holds: false}}
	d := m.Drift(r, facts, "retire")
	if len(d) != 1 || d[0].Phase != "cutover" || d[0].Record || !d[0].Live {
		t.Fatalf("drift %+v", d)
	}
	if !strings.Contains(d[0].String(), "does not hold on the record but holds live: the new store") {
		t.Errorf("%s", d[0])
	}
	if d := m.Drift(r, facts, "cutover"); len(d) != 0 {
		t.Errorf("phases from upTo on are not compared: %+v", d)
	}
	steps := m.Adopt(r, facts, t0)
	for _, s := range steps {
		r.Add(s)
	}
	if got := m.Done(r); !reflect.DeepEqual(got, []string{"run", "prove", "cutover"}) {
		t.Errorf("after adopting, done %v", got)
	}
	if steps[0].Evidence["adopted"] == "" {
		t.Error("an adopted step says it was adopted")
	}
	gone := m.Adopt(r, []Fact{{Phase: "run", Holds: false, Detail: "the new store is empty"}}, t0)
	if len(gone) != 1 || !gone[0].Back || gone[0].Phase != "run" {
		t.Fatalf("a phase the live world undid is adopted as a back: %+v", gone)
	}
}

func TestTextCarriesReasonAndEvidence(t *testing.T) {
	r := rec(Step{Phase: "cutover", At: t0, Reason: "quiet hour", Evidence: map[string]string{"z": "2", "a": "1"}}, fail("retire"), back("cutover"))
	got := r.Text()
	for _, want := range []string{"- 09:00 cutover: done\n    skipped a check: quiet hour\n    a: 1\n    z: 2\n", "retire: failed, exit 1", "back from cutover: done"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

type doc struct {
	Target string `json:"target"`
	Record
}

func TestStoreSavesLoadsAndArchives(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "state"), Name: "migrate-widgets"}
	var d doc
	if found, err := s.Load(&d); found || err != nil {
		t.Fatalf("nothing yet: %v %v", found, err)
	}
	d = doc{Target: "widgets-v2", Record: rec(pass("run"))}
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(s.Path()); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("saved %v %v", st, err)
	}
	var got doc
	if found, err := s.Load(&got); !found || err != nil || got.Target != "widgets-v2" || len(got.Steps) != 1 {
		t.Fatalf("load %+v %v %v", got, found, err)
	}
	p, err := s.Archive(got, "20261014T0900")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Path()); !os.IsNotExist(err) {
		t.Error("an archived run is no longer in progress")
	}
	if a, _ := s.Archived(); len(a) != 1 || a[0] != p {
		t.Errorf("archived %v", a)
	}
	if _, err := s.Archive(got, "../x"); err == nil {
		t.Error("a stamp with a path separator is refused")
	}
	if err := os.WriteFile(s.Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(&got); err == nil {
		t.Error("a broken file is an error, never an empty run")
	}
	left, _ := filepath.Glob(filepath.Join(s.Dir, ".*"))
	if len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestStoreFallsBackToTheCopyBeforeABrokenWrite(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "state"), Name: "migrate-widgets"}
	if err := s.Save(doc{Target: "widgets-v2", Record: rec(pass("run"))}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(doc{Target: "widgets-v2", Record: rec(pass("run"), pass("prove"))}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var got doc
	if found, err := s.Load(&got); !found || err != nil || len(got.Steps) != 1 {
		t.Fatalf("want the run one step back, got %+v %v %v", got, found, err)
	}
}

func TestStoreLockKeepsASecondWriterOut(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "state"), Name: "migrate-widgets"}
	release, err := s.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lock(); !errors.Is(err, ErrBusy) {
		t.Fatalf("second lock: %v", err)
	}
	var d doc
	if err := s.Update(&d, func(bool) error { return nil }); !errors.Is(err, ErrBusy) {
		t.Fatalf("update under a held lock: %v", err)
	}
	release()
	if err := s.Update(&d, func(found bool) error {
		if found {
			t.Error("nothing saved yet")
		}
		d = doc{Target: "widgets-v2", Record: rec(pass("run"))}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var got doc
	if found, _ := s.Load(&got); !found || len(got.Steps) != 1 {
		t.Fatalf("update did not save: %+v", got)
	}
}

func TestAPassFromTheFutureIsNotRecent(t *testing.T) {
	r := rec(pass("run"), Step{Phase: "prove", At: t0.Add(3 * time.Hour)})
	err := sw().CanEnter(r, "cutover", t0)
	var nr *NotReady
	if !errors.As(err, &nr) || !strings.Contains(err.Error(), "future") {
		t.Fatalf("want a refusal naming the future stamp, got %v", err)
	}
	r = rec(pass("run"), Step{Phase: "prove", At: t0.Add(time.Minute)})
	if err := sw().CanEnter(r, "cutover", t0); err != nil {
		t.Fatalf("a minute of skew is tolerated: %v", err)
	}
}

// A skipped phase moves the run past it without counting as a pass: after cutover with prove
// skipped, Next is retire and Last is cutover, so next goes on and back undoes cutover, not run.
func TestASkippedPhaseKeepsDoneNextAndLastInStep(t *testing.T) {
	m := sw()
	r := rec(pass("run"))
	r.Add(Skip("prove", t0, "prove skipped by --skip-prove"))
	if _, ok := r.Passed("prove"); ok {
		t.Error("a skipped phase reads as passed")
	}
	if r.Ran("prove") {
		t.Error("a skip reads as a run")
	}
	if got := m.Next(r); got != "cutover" {
		t.Errorf("next after a skipped prove is %q, want cutover", got)
	}
	if got := m.Last(r); got != "run" {
		t.Errorf("last after a skipped prove is %q, want run: a skip left nothing to undo", got)
	}
	if err := m.CanEnter(r, "cutover", t0.Add(time.Minute)); err != nil {
		t.Errorf("cutover after a skipped prove: %v", err)
	}
	if err := m.CanEnter(r, "cutover", t0.Add(3*time.Hour)); err == nil {
		t.Error("a skip older than the need's Within still lets cutover start")
	}

	r.Add(pass("cutover"))
	if got, want := m.Done(r), []string{"run", "prove", "cutover"}; !reflect.DeepEqual(got, want) {
		t.Errorf("done %v, want %v", got, want)
	}
	if got := m.Next(r); got != "retire" {
		t.Errorf("next %q, want retire", got)
	}
	if got, err := m.CanUndo(r); err != nil || got != "cutover" {
		t.Errorf("undo %q, %v, want cutover", got, err)
	}

	r.Add(back("cutover"))
	if got := m.Next(r); got != "cutover" {
		t.Errorf("next after cutover was undone %q, want cutover", got)
	}
	if got := m.Last(r); got != "run" {
		t.Errorf("last after cutover was undone %q, want run", got)
	}

	if d := m.Drift(r, []Fact{{Phase: "prove", Holds: false}}, ""); len(d) != 0 {
		t.Errorf("a skipped prove with nothing live drifts: %v", d)
	}
	if !strings.Contains(r.Text(), "prove: skipped") || !strings.Contains(r.Text(), "why: prove skipped by --skip-prove") {
		t.Errorf("the text does not show the skip:\n%s", r.Text())
	}
}

// A pass after a skip replaces it, and a failed run after a skip outweighs it.
func TestTheNewestRunOfAPhaseWinsOverASkip(t *testing.T) {
	m := sw()
	r := rec(pass("run"), Skip("prove", t0, "skipped"), pass("prove"))
	if _, ok := r.Passed("prove"); !ok {
		t.Error("a pass after a skip does not hold")
	}
	r = rec(pass("run"), Skip("prove", t0, "skipped"), fail("prove"))
	if got := m.Next(r); got != "prove" {
		t.Errorf("next after a failed prove that followed a skip is %q, want prove", got)
	}
	if _, ok := r.SkippedStep("prove"); ok {
		t.Error("a failed run after a skip still reads as skipped")
	}
}

// A skip keeps the step's JSON shape, survives a round trip, and reads to a binary from before
// skips existed as a failed run, never as a pass.
func TestASkipRoundTripsAndReadsAsAFailureToAnOldReader(t *testing.T) {
	b, err := json.Marshal(rec(pass("run"), Skip("prove", t0, "skipped")))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "skipped\":") {
		t.Errorf("a skip added a field to the record: %s", b)
	}
	var back Record
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if _, ok := back.SkippedStep("prove"); !ok || sw().Next(back) != "cutover" {
		t.Errorf("the skip did not survive the round trip: %s", b)
	}
	if back.Steps[1].Exit == 0 {
		t.Errorf("an old reader sees the skip as a pass: %s", b)
	}
	if back.Steps[1].Skipped() == (Step{Phase: "prove", Exit: -1}).Skipped() {
		t.Error("a process ended by a signal, exit -1, reads as a skip")
	}
}
