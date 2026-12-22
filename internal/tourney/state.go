package tourney

import (
	"errors"
	"fmt"
	"slices"

	"tailchess/internal/chess"
)

// StateVersion is the format of State that this program writes and reads.
const StateVersion = 1

// State is a whole tournament as data, for a JSON file.
type State struct {
	Version   int         `json:"version"`
	Config    Config      `json:"config"`
	Players   []Player    `json:"players"`
	Withdrawn []string    `json:"withdrawn,omitempty"`
	Rounds    [][]Pairing `json:"rounds,omitempty"`
}

// State is a copy of the tournament.
func (t *Tournament) State() State {
	s := State{Version: StateVersion, Config: t.cfg, Players: slices.Clone(t.players)}
	for i, p := range t.players {
		if t.withdrawn[i] {
			s.Withdrawn = append(s.Withdrawn, p.ID)
		}
	}
	for _, ps := range t.rounds {
		s.Rounds = append(s.Rounds, slices.Clone(ps))
	}
	return s
}

// Restore continues a saved tournament. It accepts only a state that the rules can lead to,
// as far as later calls depend on it: a file that was edited or damaged gives an error.
func Restore(s State) (*Tournament, error) {
	t, err := restore(s)
	if err != nil {
		return nil, fmt.Errorf("saved tournament: %w", err)
	}
	return t, nil
}

func restore(s State) (*Tournament, error) {
	if s.Version != StateVersion {
		return nil, fmt.Errorf("version %d is not supported (this program reads %d)", s.Version, StateVersion)
	}
	t, err := New(s.Config, s.Players)
	if err != nil {
		return nil, err
	}
	for _, id := range s.Withdrawn {
		i, ok := t.index[id]
		if !ok || t.withdrawn[i] {
			return nil, fmt.Errorf("the withdrawn player %.40q is unknown or listed twice", id)
		}
		t.withdrawn[i] = true
	}
	if len(s.Rounds) > t.Rounds() {
		return nil, fmt.Errorf("%d rounds were played but only %d are planned", len(s.Rounds), t.Rounds())
	}
	for i, ps := range s.Rounds {
		// The rounds before this one are already checked and in t, and finished: the plan of
		// a knockout round comes from their winners.
		if !t.RoundDone() {
			return nil, fmt.Errorf("round %d has unfinished games but is not the last", i)
		}
		if err := t.checkRound(i+1, ps); err != nil {
			return nil, fmt.Errorf("round %d: %w", i+1, err)
		}
		t.rounds = append(t.rounds, slices.Clone(ps))
	}
	if t.left() < 1 {
		return nil, errors.New("no player is left")
	}
	return t, nil
}

// checkRound checks the pairings of the round after those in t.
func (t *Tournament) checkRound(round int, ps []Pairing) error {
	if len(ps) > 2*len(t.players) {
		return errors.New("too many pairings")
	}
	at := make(map[string]Pairing, len(t.players)) // the first game or bye of each player
	firsts, byes := 0, 0
	for i, p := range ps {
		_, white := t.index[p.White]
		_, black := t.index[p.Black]
		switch {
		case p.Round != round:
			return fmt.Errorf("a pairing says it is of round %d", p.Round)
		case !white, p.Bye && p.Black != "", !p.Bye && !black, p.White == p.Black:
			return fmt.Errorf("board %d has no valid players", p.Board)
		case p.Result > chess.Draw, p.Bye && p.Result != chess.WhiteWins:
			return fmt.Errorf("board %d has no valid result", p.Board)
		case open(p) && (t.out(p.White) || t.out(p.Black)):
			return fmt.Errorf("board %d waits for a player who withdrew", p.Board)
		case t.cfg.Format != Knockout && p.Board != i+1:
			return fmt.Errorf("board %d is out of order", p.Board)
		case p.Replay != 0 || p.TieOf != 0:
			continue // checkReplays
		case firsts != i:
			return fmt.Errorf("board %d comes after a replay", p.Board)
		}
		firsts++
		byes += btoi(p.Bye)
		for _, id := range []string{p.White, p.Black} {
			if _, twice := at[id]; twice {
				return fmt.Errorf("player %.40q is paired twice", id)
			}
			if id != "" {
				at[id] = p
			}
		}
	}
	for i, p := range t.players {
		if _, ok := at[p.ID]; !ok && !t.withdrawn[i] && t.cfg.Format != Knockout {
			return fmt.Errorf("player %.40q is not paired", p.ID)
		}
	}
	if err := t.checkReplays(round, ps[:firsts], ps[firsts:]); err != nil {
		return err
	}
	if t.cfg.Format == Swiss {
		if byes > 1 {
			return errors.New("more than one bye")
		}
		return nil
	}
	return t.checkPlan(round, at, firsts)
}

// checkReplays wants one replay for each drawn knockout game, and no other.
func (t *Tournament) checkReplays(round int, firsts, replays []Pairing) error {
	drawn := make(map[int]Pairing)
	if t.cfg.Format == Knockout {
		for _, p := range firsts {
			if p.Result == chess.Draw {
				drawn[p.Board] = p
			}
		}
	}
	for i, p := range replays {
		first, ok := drawn[p.TieOf]
		if !ok || p.Bye || p.Replay != 1 || p.Board != t.bracketSize()>>round+1+i ||
			p.White != first.Black || p.Black != first.White {
			return fmt.Errorf("board %d is not a valid replay", p.Board)
		}
		delete(drawn, p.TieOf)
	}
	if len(drawn) > 0 {
		return errors.New("a drawn tie has no replay")
	}
	return nil
}

// checkPlan compares a round with the table or the bracket. Only a player who withdrew can
// be missing from their slot.
func (t *Tournament) checkPlan(round int, at map[string]Pairing, firsts int) error {
	matched := 0
	for _, s := range t.slots(round) {
		w, hasW := at[s.white]
		b, hasB := at[s.black]
		p := w
		ok := false
		switch {
		case hasW && hasB:
			ok = w == b && w.White == s.white
		case hasW:
			ok = w.Bye && t.out(s.black)
		case hasB:
			p = b
			ok = b.Bye && t.out(s.white)
		default:
			if t.out(s.white) && t.out(s.black) {
				continue
			}
		}
		if !ok || (s.board != 0 && p.Board != s.board) {
			return errors.New("the pairings do not follow from the rounds before")
		}
		matched++
	}
	if matched != firsts {
		return errors.New("the pairings do not follow from the rounds before")
	}
	return nil
}
