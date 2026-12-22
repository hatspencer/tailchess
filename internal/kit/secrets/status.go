package secrets

import (
	"fmt"

	"tailchess/internal/kit/tool"
)

// Status is what a doctor check reports about the store. Building it never prompts and is
// bounded by the store's timeout.
type Status struct {
	// Policy is the policy in force.
	Policy Policy
	// Backend is where a Set would write now (Store.Backend).
	Backend string
	// Keyring is the keyring considered on this platform, "" when there is none.
	Keyring string
	// KeyringOK reports whether that keyring can be used without prompting.
	KeyringOK bool
	// Reason says why the keyring is not used, "" when it is or none was considered.
	Reason string
	// Dir is the fallback directory, "" when there is none.
	Dir string
	// DirProblem is a problem with Dir's permissions, "" when there is none.
	DirProblem string
	// Hint is the one thing to do about a problem, "" when nothing needs doing.
	Hint string
}

// OK reports whether writes have somewhere safe to go.
func (st Status) OK() bool {
	return st.Policy == PolicyOff || (st.Backend != BackendNone && st.DirProblem == "")
}

// Summary is one line for a doctor report, for instance "secret-service (keyring)" or
// "file in ~/.config/tchess/secrets: keyring not available: it is locked, ...".
func (st Status) Summary() string {
	switch {
	case st.Policy == PolicyOff:
		return "turned off (" + tool.Env("SECRETS") + "=off)"
	case st.Backend == BackendNone:
		return "no usable store: " + st.Reason
	case st.Backend == BackendFile && st.Reason != "":
		return fmt.Sprintf("file in %s (%s)", st.Dir, st.Reason)
	case st.Backend == BackendFile:
		return "file in " + st.Dir
	}
	return st.Backend + " (keyring)"
}

// Status probes the store and reports which backend is active and why.
func (s *Keystore) Status() Status {
	st := Status{Policy: s.policy, Dir: s.Dir()}
	if s.ring != nil {
		st.Keyring = s.ring.Name()
		st.KeyringOK = s.ringUsable()
		if !st.KeyringOK {
			st.Reason = s.unavailable().Error()
		}
	} else {
		switch s.policy {
		case PolicyFile:
			st.Reason = "keyring not used (" + tool.Env("SECRETS") + "=file)"
		case PolicyAuto, PolicyKeyring:
			st.Reason = "no keyring on this platform"
		}
	}
	st.Backend = s.Backend()
	if s.file != nil {
		if err := s.file.CheckDir(); err != nil {
			st.DirProblem = err.Error()
		}
	}
	switch {
	case st.DirProblem != "":
		st.Hint = "chmod 700 " + st.Dir + " && chmod 600 " + st.Dir + "/*"
	case st.Backend == BackendNone && s.policy == PolicyKeyring:
		st.Hint = "unlock the keyring, or set " + tool.Env("SECRETS") + "=auto to allow the file fallback"
	case st.Backend == BackendFile && st.Keyring != "" && !st.KeyringOK:
		st.Hint = "values are in files readable only by you; unlock or install the keyring to use it instead"
	}
	return st
}

// CurrentStatus is Open().Status(): the doctor check for the running tool.
func CurrentStatus() Status { return Open().Status() }
