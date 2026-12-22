// Package secrets keeps a tool's named secrets (API tokens, passwords, keys) in the operating
// system's keyring when one is usable, and in a directory of mode-0600 files when it is not.
//
// # The defining rule: never prompt, never hang
//
// A command that reads a token on its way to doing something else must not stop to raise a
// desktop "unlock your keyring" dialog, and must not wait indefinitely on a keyring daemon
// that is not answering. A dialog in the middle of a command is either invisible (an SSH
// session, a tmux pane on another monitor, a CI runner) and so looks like a hang, or it is
// a password request the user did not expect from a command-line tool and learns to click
// through. Both are worse than the command carrying on without the keyring. So:
//
//   - The store never asks a keyring to unlock. On Linux it checks the Secret Service's
//     default collection over D-Bus first (busctl, or gdbus where busctl is missing) and
//     treats a locked collection as unavailable, because secret-tool, like every libsecret
//     client, unlocks (that is: prompts) before it reads. No default collection is treated
//     the same way, since creating one is a prompt too. Where the lock state cannot be
//     checked without risking a prompt the keyring is not used.
//   - Every keyring call is bounded by Timeout (DefaultTimeout, <PREFIX>_SECRETS_TIMEOUT).
//     The helper process runs under a context and is killed at the deadline. A keyring that
//     hangs costs a command a moment, not the command.
//   - A keyring that fails once is not asked again by the same Keystore: a command that
//     reads five secrets pays for one timeout, not five.
//   - The Secret Service is skipped altogether when there is no session bus
//     ($DBUS_SESSION_BUS_ADDRESS or $XDG_RUNTIME_DIR/bus): an SSH login, a container, a
//     headless box. Without an address a D-Bus client may try to autolaunch a bus, which is
//     slow and starts a daemon nobody asked for.
//   - On macOS the login keychain is used through /usr/bin/security. An item that program
//     created is readable by it without a dialog while the keychain is unlocked; over SSH a
//     locked keychain answers "User interaction is not allowed" rather than prompting, and
//     the store falls back. A locked keychain in a desktop session can still raise a dialog;
//     the timeout bounds it and kills the helper, which takes its request with it.
//
// # Fallback policy
//
// <PREFIX>_SECRETS selects the policy (PolicyFromEnv):
//
//	auto     the keyring when it is usable, the files when it is not (default)
//	keyring  the keyring only: an unusable keyring is an error, never a silent file write
//	file     the files only; the keyring is never touched (headless machines, tests)
//	off      no store: reads find nothing, writes are refused
//
// Under auto a read tries the keyring first and then the files, so a value written while
// the keyring was unreachable is still found once it is back. A successful keyring write
// removes any file copy, so a stale file is not found the day the keyring is not.
//
// A keyring error that is not "unavailable" (the keyring answered, and refused) is reported,
// not papered over by a file write: falling back there would put a secret on disk that the
// user believes is in the keyring.
//
// # The file fallback and its limits
//
// One file per secret in Dir (<config dir>/secrets, or <PREFIX>_SECRETS_DIR): the directory
// 0700, every file 0600, written whole through a temporary file and a rename (fsx.WriteFile)
// so an interrupted write leaves the old value, never half of the new one. Mutations hold a
// kernel lock (flock) on the directory, so two shells writing at once cannot lose an update.
// A secret file that is group- or world-accessible, or is not a regular file, is refused
// (ErrInsecure) rather than read: something changed its mode, and quietly using it would
// teach the user that the mode does not matter.
//
// The files are plain text protected only by Unix permissions. They keep a secret from
// other users of the machine; they do not keep it from anything running as the same user,
// from root, from a backup of the home directory, or from a disk read without full-disk
// encryption. That is the same protection a token in a dotfile gets, and it is why the
// keyring is preferred whenever it can be used without a prompt. Say so where the user
// chooses (setup) and where they check (doctor).
//
// The keyring cannot list its entries cheaply without an unlock, so the store keeps an index
// of the names (never the values) it put in the keyring, in Dir/.index. List reports those
// names and the files; an entry removed by hand from the keyring stays listed until Delete.
//
// Values are never logged, never put in an error message and never passed on a command line:
// secret-tool reads the value from stdin, and /usr/bin/security is driven through its
// interactive mode on stdin, so the value never appears in the process table.
//
// # Secrets never come from argv
//
// A secret on a command line is in shell history and visible to every user through ps. A
// command that stores one reads it with ReadSecret: a no-echo prompt on a terminal (the kit's
// prompt.Reader satisfies Asker), the whole of stdin when stdin is a pipe:
//
//	printf %s "$TOKEN" | tchess secret set API_TOKEN
//
// Show a stored value only through Mask.
//
// # Usage
//
//	st := secrets.Open() // policy, directory and timeout from the tool identity and env
//	if err := st.Set("API_TOKEN", token); err != nil {
//		return err
//	}
//	tok, err := st.Get("API_TOKEN")
//	switch {
//	case errors.Is(err, secrets.ErrNotFound):
//		// not configured: tell the user to run setup
//	case err != nil:
//		return err
//	}
//	fmt.Println("token", secrets.Mask(tok), "in", st.Backend())
//
// # Wiring it into setup and doctor
//
// A setup wizard asks for the token with ReadSecret(reader, os.Stdin, "API token:"), offering
// the stored value as kept rather than shown, stores it with Set, and then reports where it
// went with Backend() (and, when that is BackendFile, one line on what the file protects
// against). The config layer reads secrets through Get, with precedence flag, then
// <PREFIX>_<KEY> environment, then the store, so a CI job can still inject a value.
//
// A doctor check calls Status(): it never prompts, is bounded by the timeout, and returns the
// policy, the backend writes would use, the keyring considered and why it is or is not usable,
// and any problem with the fallback directory's permissions. Report Status.Summary() as the
// check line and Status.Hint as its fix.
//
// Tests drive NewMemory, or New with a fake Keyring, and never the real keyring.
package secrets
