package platform

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"tailchess/internal/kit/tool"
)

// EnvContainerEngine, <PREFIX>_CONTAINER_ENGINE, overrides which container engines are tried, as a space-separated list.
// The same variable build.sh reads, so one machine cannot have the script and the binary
// disagreeing about which engine it has.
var EnvContainerEngine = tool.Env("CONTAINER_ENGINE")

func init() { tool.OnSet(func() { EnvContainerEngine = tool.Env("CONTAINER_ENGINE") }) }

// ContainerEngine names the engine to use: Docker when its daemon answers, otherwise Podman.
// Both are first-class on macOS and Linux, and the search order matches build.sh.
//
// The daemon is probed rather than only the executable, because an installed Docker with a
// stopped daemon is the ordinary case on a laptop, and noticing it here is what makes the fall
// through to a working Podman happen. `info` is the cheapest command that needs the daemon, and it is bounded by
// EngineProbeTimeout so a wedged daemon costs a few seconds rather than a hang.
//
// Shared rather than duplicated: an update builds in a container, build.sh picks one too, and
// two copies of this would drift into disagreeing about the same machine. The override is
// <PREFIX>_CONTAINER_ENGINE, a space-separated list tried in order.
func ContainerEngine() (string, bool) {
	for _, name := range containerEngineCandidates() {
		if _, ok := LookPath(name); !ok {
			continue
		}
		if probeEngine(name) == nil {
			return name, true
		}
	}
	return "", false
}

// EngineProbeTimeout bounds each `<engine> info`. A daemon that is wedged rather than stopped
// (a Docker Desktop VM halfway through starting, a Podman machine whose socket accepts and
// never answers) would otherwise hang doctor and update with it. A healthy daemon answers in
// well under a second; a cold Podman machine can take a few.
var EngineProbeTimeout = 5 * time.Second

// probeEngine runs `name info` under EngineProbeTimeout, killing it at the deadline.
func probeEngine(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), EngineProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, "info")
	// The engine may leave a helper holding the output pipes; without WaitDelay a killed
	// probe could still wait for them.
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

// ContainerEngineName resolves an engine without probing its daemon, for the cases that only
// need the name to write down: rendering a configuration file that will launch it later.
//
// Deliberately separate from ContainerEngine. A daemon that is not running right now is no
// reason to write the wrong engine into a file that outlives this moment, and a probe that
// takes a second is no reason to slow down a render.
func ContainerEngineName() (string, bool) {
	for _, name := range containerEngineCandidates() {
		if _, ok := LookPath(name); ok {
			return name, true
		}
	}
	return "", false
}

// containerEngineCandidates is the one place the order and the override live.
func containerEngineCandidates() []string {
	if v := strings.TrimSpace(os.Getenv(EnvContainerEngine)); v != "" {
		return strings.Fields(v)
	}
	return []string{"docker", "podman"}
}

// InstallHint is a short, provider-neutral hint for getting a working container engine on this
// OS, for doctor and for the error an update prints when it finds none. It names what to
// install and the one thing people most often miss: that the engine needs a running daemon or
// VM, not only its command on PATH.
func InstallHint() string {
	installed, _ := ContainerEngineName()
	return installHint(runtime.GOOS, installed, EnvContainerEngine)
}

func installHint(goos, installed, override string) string {
	if installed != "" {
		switch {
		case goos == "darwin" && installed == "podman":
			return "podman is installed but not answering: run `podman machine init` once, then `podman machine start`"
		case goos == "darwin":
			return installed + " is installed but its daemon is not answering: start Docker Desktop (or another Docker VM)"
		case installed == "podman":
			return "podman is installed but `podman info` fails: check `podman info` for the reason"
		default:
			return installed + " is installed but its daemon is not answering: start it (`sudo systemctl start docker`) " +
				"or add yourself to the docker group"
		}
	}
	var hint string
	switch goos {
	case "darwin":
		hint = "install Docker Desktop, or Podman (`brew install podman`, then `podman machine init` and `podman machine start`)"
	case "linux":
		hint = "install Podman or Docker from your distribution's packages (for example `sudo apt install podman` " +
			"or `sudo dnf install podman`); rootless Podman needs no daemon"
	default:
		hint = "install Docker or Podman"
	}
	return hint + "; " + override + " picks a different engine command"
}
