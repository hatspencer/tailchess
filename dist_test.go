package main

// Build-contract tests.
//
// These assert agreements that cross the boundary between the Go code and the shell scripts
// that build and install it. No per-package test can see both sides, and the two are only
// correct together: `tchess update` runs the clone's build.sh by name and then looks for the
// binary it produced; install.sh runs the same build.sh and hands the binary environment
// variables that the installer reads; the version the binary reports is whatever build.sh
// stamped into variables of the version package. Each side can drift silently on its own —
// a renamed variable makes -X a no-op, a renamed binary makes every update fail — so the
// agreements are written down here, where `./build.sh check` enforces them.
//
// The scripts are read with comments removed (withoutComments), so an assertion about what a
// file does cannot be satisfied by prose about what it does.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// withoutComments strips whole-line # and // comments. The comments in these files explain
// the very flags being asserted, which would make every positive check pass after the flag
// itself was deleted; and a comment explaining why something is absent reads exactly like the
// thing being present.
func withoutComments(src string) string {
	var kept []string
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(name))
	if err != nil {
		t.Fatalf("cannot read %s: %v", name, err)
	}
	return string(data)
}

func buildScript(t *testing.T) string   { return withoutComments(readFile(t, "build.sh")) }
func installScript(t *testing.T) string { return withoutComments(readFile(t, "install.sh")) }

// shellVar reads a top-level `NAME=value` or `NAME=${OVERRIDE:-value}` assignment and returns
// the value a plain run uses.
func shellVar(t *testing.T, src, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^` + name + `=(.+)$`).FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("no top-level %s= assignment", name)
	}
	v := strings.Trim(strings.TrimSpace(m[1]), `"'`)
	if d := regexp.MustCompile(`^\$\{[A-Z0-9_]+:-(.*)\}$`).FindStringSubmatch(v); d != nil {
		return d[1]
	}
	return v
}

// goModule is the module line of go.mod.
func goModule(t *testing.T) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindStringSubmatch(readFile(t, "go.mod"))
	if m == nil {
		t.Fatal("go.mod has no module line")
	}
	return m[1]
}

// identity finds the tool.Identity composite literal in internal/app and returns its string
// fields. Parsed rather than imported, so a contract failure here never hides behind a
// compile error somewhere else in the tree.
func identity(t *testing.T) map[string]string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("internal", "app", "*.go"))
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		var found map[string]string
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok || found != nil {
				return found == nil
			}
			sel, ok := lit.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Identity" {
				return true
			}
			found = map[string]string{}
			for _, e := range lit.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, _ := kv.Key.(*ast.Ident)
				val, _ := kv.Value.(*ast.BasicLit)
				if key != nil && val != nil && val.Kind == token.STRING {
					found[key.Name], _ = strconv.Unquote(val.Value)
				}
			}
			return false
		})
		if found != nil {
			return found
		}
	}
	t.Fatal("no tool.Identity literal in internal/app; the contract tests read the tool's name from it")
	return nil
}

// TestTheBuildImagesAreFullyQualified: Podman enforcing short names asks which registry a bare
// "golang" means, and `tchess update` runs build.sh with no terminal to answer on, so an
// unqualified image turns every background update into a hang or a failure.
func TestTheBuildImagesAreFullyQualified(t *testing.T) {
	src := buildScript(t)
	for _, name := range []string{"IMAGE", "RACE_IMAGE"} {
		image := shellVar(t, src, name)
		host, _, ok := strings.Cut(image, "/")
		if !ok || !(strings.Contains(host, ".") || strings.Contains(host, ":") || host == "localhost") {
			t.Errorf("%s=%s does not name its registry (want e.g. docker.io/library/golang:<ver>)", name, image)
		}
		if !strings.Contains(image, ":") && !strings.Contains(image, "@sha256:") {
			t.Errorf("%s=%s pins no tag or digest, so builds change whenever upstream moves", name, image)
		}
	}
}

// TestTheBuildIsStaticReadonlyAndTrimmed: CGO_ENABLED=0 is what lets a binary built in an
// alpine container run on any host; -mod=readonly keeps a build from rewriting go.mod
// underneath itself; -trimpath keeps host paths out of the binary so builds are reproducible.
func TestTheBuildIsStaticReadonlyAndTrimmed(t *testing.T) {
	src := buildScript(t)
	for _, want := range []string{"CGO_ENABLED", "CGO=0", "-mod=readonly", "-trimpath", "-buildvcs=false"} {
		if !strings.Contains(src, want) {
			t.Errorf("build.sh does not contain %s", want)
		}
	}
	for _, bad := range []string{"-mod=mod", "-mod=vendor"} {
		if strings.Contains(src, bad) {
			t.Errorf("build.sh passes %s; a build must never change what it builds", bad)
		}
	}
	if !strings.Contains(src, "GOMODCACHE") {
		t.Error("build.sh does not mount a module cache, so every container build downloads everything again")
	}
}

// TestTheBuildStampsTheVersionPackage: -X on a variable that does not exist is silently
// ignored by the linker, so a rename in the version package would produce binaries that
// report "dev" while looking perfectly healthy.
func TestTheBuildStampsTheVersionPackage(t *testing.T) {
	src := buildScript(t)
	pkg := strings.ReplaceAll(shellVar(t, src, "VERSION_PKG"), "$MODULE", shellVar(t, src, "MODULE"))
	if want := goModule(t) + "/internal/kit/version"; pkg != want {
		t.Fatalf("build.sh stamps %s, but the version package is %s", pkg, want)
	}

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, filepath.Join("internal", "kit", "version"), func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]bool{}
	for _, p := range pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				gd, ok := d.(*ast.GenDecl)
				if !ok || gd.Tok != token.VAR {
					continue
				}
				for _, s := range gd.Specs {
					for _, n := range s.(*ast.ValueSpec).Names {
						vars[n.Name] = true
					}
				}
			}
		}
	}

	stamped := regexp.MustCompile(`-X \$VERSION_PKG\.([A-Za-z_][A-Za-z0-9_]*)=`).FindAllStringSubmatch(src, -1)
	seen := map[string]bool{}
	for _, m := range stamped {
		seen[m[1]] = true
		if !vars[m[1]] {
			t.Errorf("build.sh stamps version.%s, which the version package does not declare", m[1])
		}
	}
	for _, want := range []string{"Commit", "Dirty", "Version", "Date"} {
		if !seen[want] {
			t.Errorf("build.sh does not stamp version.%s", want)
		}
	}
}

// TestTheUpdaterFindsTheBinaryTheBuildProduces: the updater runs `sh ./build.sh build` in its
// clone and then execs <clone>/<tool name>. A binary renamed on one side only makes every
// update fail after a successful build.
func TestTheUpdaterFindsTheBinaryTheBuildProduces(t *testing.T) {
	src := buildScript(t)
	id := identity(t)
	if b := shellVar(t, src, "BINARY"); b != id["Name"] {
		t.Errorf("build.sh writes ./%s, the identity names the tool %q", b, id["Name"])
	}
	if m := shellVar(t, src, "MODULE"); m != goModule(t) {
		t.Errorf("build.sh MODULE=%s, go.mod says %s", m, goModule(t))
	}
	if m := id["Module"]; m != "" && m != goModule(t) {
		t.Errorf("the identity's Module is %q, go.mod says %s; the updater would refuse its own clone", m, goModule(t))
	}
	if !strings.Contains(src, `build_one "$target" "./$BINARY"`) {
		t.Error("build.sh build no longer writes ./$BINARY")
	}

	updater := withoutComments(readFile(t, "internal/kit/install/update.go"))
	for _, needle := range []string{
		`"sh", "./build.sh", "build"`,
		"filepath.Join(dir, tool.Name())",
		"platform.EnvContainerEngine",
		"UserHomeDir",
	} {
		if !strings.Contains(updater, needle) {
			t.Errorf("the updater does not contain %s", needle)
		}
	}
	// The update must build only in a container through build.sh: a host `go build` is a
	// different program, made with whichever Go the machine happens to carry.
	for _, bad := range []string{`LookPath("go")`, `"go", "build"`} {
		if strings.Contains(updater, bad) {
			t.Errorf("the updater contains %s; updates build only through build.sh", bad)
		}
	}
}

// TestTheScriptsAndTheBinaryShareTheirEnvironment: the engine override is read by build.sh,
// install.sh and the binary, so one machine cannot have them disagreeing; and install.sh hands
// the installer the commit and branch through variables the installer actually reads.
func TestTheScriptsAndTheBinaryShareTheirEnvironment(t *testing.T) {
	build, inst := buildScript(t), installScript(t)
	for name, src := range map[string]string{"build.sh": build, "install.sh": inst} {
		if !strings.Contains(src, "${TCHESS_CONTAINER_ENGINE:-docker podman}") {
			t.Errorf("%s does not read TCHESS_CONTAINER_ENGINE with the default order docker podman", name)
		}
	}
	if !strings.Contains(readFile(t, "internal/kit/platform/engine.go"), `tool.Env("CONTAINER_ENGINE")`) {
		t.Error("the binary no longer reads <PREFIX>_CONTAINER_ENGINE")
	}
	installer := readFile(t, "internal/kit/install/install.go")
	for _, suffix := range []string{"INSTALL_BRANCH", "INSTALL_VERSION"} {
		if !strings.Contains(installer, `tool.Env("`+suffix+`")`) {
			t.Errorf("the installer no longer reads <PREFIX>_%s", suffix)
		}
		if !strings.Contains(inst, "TCHESS_"+suffix+"=") {
			t.Errorf("install.sh does not pass TCHESS_%s to the installer", suffix)
		}
	}

	// Every knob install.sh reads carries the tool's prefix; the rest are the standard
	// variables of a POSIX environment.
	standard := map[string]bool{"HOME": true, "PATH": true, "NO_COLOR": true, "TERM": true}
	for _, m := range regexp.MustCompile(`(?m)^\s*([A-Z_][A-Z0-9_]*)=`).FindAllStringSubmatch(inst, -1) {
		standard[m[1]] = true // the script's own variables
	}
	for _, m := range regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)`).FindAllStringSubmatch(inst, -1) {
		if !strings.HasPrefix(m[1], "TCHESS_") && !standard[m[1]] {
			t.Errorf("install.sh reads ${%s}; its knobs use the TCHESS_ prefix", m[1])
		}
	}
}

// TestThePlatformsCoverThisMachine: dist builds PLATFORMS, and the platforms are the ones the
// code is written and tested for.
func TestThePlatformsCoverThisMachine(t *testing.T) {
	supported := map[string]bool{"darwin/arm64": true, "darwin/amd64": true, "linux/amd64": true, "linux/arm64": true}
	platforms := strings.Fields(shellVar(t, buildScript(t), "PLATFORMS"))
	have := map[string]bool{}
	for _, p := range platforms {
		have[p] = true
		if !supported[p] {
			t.Errorf("build.sh builds %s, which nothing here is written or tested for", p)
		}
	}
	if here := runtime.GOOS + "/" + runtime.GOARCH; supported[here] && !have[here] {
		t.Errorf("build.sh PLATFORMS %v leaves out this machine, %s", platforms, here)
	}
	if strings.Contains(buildScript(t), "sha256sum ./*") || strings.Contains(buildScript(t), "shasum -a 256 ./*") {
		t.Error("build.sh checksums ./*; SHA256SUMS names bare files so it verifies wherever they are copied")
	}
}

// TestThereIsOneBuildRoute: a Makefile with a plain `go build` next to build.sh would be a
// second, uncontainerised route whose output depends on the machine's Go.
func TestThereIsOneBuildRoute(t *testing.T) {
	for _, f := range []string{"Makefile", "makefile", "GNUmakefile"} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s exists; the tool builds only through build.sh, in a container", f)
		}
	}
}

// TestNothingBuiltOrVendoredIsTracked: binaries and vendor trees do not belong in git. Read
// from .gitignore rather than asked of git, because `./build.sh check` runs in a container
// with no git, and a test that skips the way everyone runs it is not a test.
func TestNothingBuiltOrVendoredIsTracked(t *testing.T) {
	binary := shellVar(t, buildScript(t), "BINARY")
	ignored := map[string]bool{}
	for _, line := range strings.Split(readFile(t, ".gitignore"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ignored[strings.TrimSuffix(strings.TrimPrefix(line, "/"), "/")] = true
	}
	for _, want := range []string{binary, "dist", "vendor"} {
		if !ignored[want] {
			t.Errorf(".gitignore does not ignore %s", want)
		}
	}
	if _, err := os.Stat(filepath.Join("vendor", "modules.txt")); err == nil {
		t.Error("a vendor/ tree is present; builds would read it instead of the module cache")
	}
	if _, err := exec.LookPath("git"); err != nil {
		return
	}
	for _, path := range []string{binary, "dist", "vendor"} {
		out, err := exec.Command("git", "ls-files", "--", path).Output()
		if err == nil && len(strings.Fields(string(out))) > 0 {
			t.Errorf("%s is committed; run: git rm -r --cached %s", path, path)
		}
	}
}

// TestEveryDirectDependencyIsPinnedInGoSum: with no vendor/, go.sum is the whole of what says
// which code a -mod=readonly build may compile. A missing line is invisible on the machine
// that added the dependency and fails for everyone else.
func TestEveryDirectDependencyIsPinnedInGoSum(t *testing.T) {
	sum := readFile(t, "go.sum")
	gomod := readFile(t, "go.mod")
	var reqs []string
	for _, block := range regexp.MustCompile(`(?s)require \((.*?)\)`).FindAllStringSubmatch(gomod, -1) {
		reqs = append(reqs, strings.Split(block[1], "\n")...)
	}
	for _, m := range regexp.MustCompile(`(?m)^require ([^(\s].*)$`).FindAllStringSubmatch(gomod, -1) {
		reqs = append(reqs, m[1])
	}
	for _, line := range reqs {
		if strings.Contains(line, "// indirect") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 || strings.HasPrefix(f[0], "//") {
			continue
		}
		if !strings.Contains(sum, f[0]+" "+f[1]+"/go.mod ") {
			t.Errorf("go.sum does not pin %s %s; run ./build.sh tidy and commit the result", f[0], f[1])
		}
	}
}

// TestTheInstallerRunsOnlyFromItsLastLine: install.sh is piped from the network into sh. If
// the download is cut short, sh runs whatever arrived; with every action inside functions and
// the only call on the last line, a truncated script defines functions and runs nothing.
func TestTheInstallerRunsOnlyFromItsLastLine(t *testing.T) {
	raw := strings.TrimRight(readFile(t, "install.sh"), "\n")
	lines := strings.Split(raw, "\n")
	if last := lines[len(lines)-1]; last != `main "$@"` {
		t.Fatalf(`install.sh ends with %q, want main "$@"`, last)
	}
	allowed := regexp.MustCompile(`^(set -eu|[A-Z_][A-Z0-9_]*=[^$(` + "`" + `]*|[a-z_][a-z0-9_]*\(\) \{.*)$`)
	depth := 0
	for i, line := range lines[:len(lines)-1] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if depth == 0 {
			if !allowed.MatchString(line) {
				t.Errorf("install.sh:%d runs at top level: %q; only assignments of constants and function definitions may", i+1, line)
			}
		}
		// Functions are written with `name() {` at column 0 and close with `}` at column 0;
		// one-liners open and close on the same line.
		if regexp.MustCompile(`^[a-z_][a-z0-9_]*\(\) \{`).MatchString(line) && !strings.HasSuffix(trimmed, "}") {
			depth++
		}
		if line == "}" {
			depth--
		}
	}
	if depth != 0 {
		t.Errorf("install.sh function braces do not balance (depth %d); the column-0 convention was broken", depth)
	}
}

// TestTheInstallerNeverReadsStdin: when piped, stdin IS the script. Anything that reads it
// swallows the rest of the installer as input: a prompt answered with code, or a child that
// eats the lines sh has not executed yet.
func TestTheInstallerNeverReadsStdin(t *testing.T) {
	src := installScript(t)
	if regexp.MustCompile(`(^|[;&|(]|\s)read\s`).MatchString(src) {
		t.Error("install.sh uses read; stdin is the script itself when piped")
	}
	for i, line := range strings.Split(src, "\n") {
		if strings.Contains(line, "./build.sh") && !strings.Contains(line, "</dev/null") {
			t.Errorf("install.sh line %d runs build.sh without </dev/null: %q", i+1, strings.TrimSpace(line))
		}
		if strings.Contains(line, " purge") && strings.Contains(line, `"$bin"`) && !strings.Contains(line, "</dev/tty") {
			t.Errorf("install.sh line %d runs purge without </dev/tty: %q", i+1, strings.TrimSpace(line))
		}
	}
	if strings.Contains(src, " -it ") || strings.Contains(src, " -i ") {
		t.Error("install.sh starts something interactive")
	}
}

// TestTheScriptsParse: a syntax error in install.sh is found by the first person who pipes it
// into sh, so both scripts are checked here; shellcheck too where it is installed.
func TestTheScriptsParse(t *testing.T) {
	scripts := []string{"build.sh", "install.sh"}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	for _, s := range scripts {
		if out, err := exec.Command(sh, "-n", s).CombinedOutput(); err != nil {
			t.Errorf("sh -n %s: %v\n%s", s, err, out)
		}
	}
	sc, err := exec.LookPath("shellcheck")
	if err != nil {
		t.Log("shellcheck not installed; skipping the lint half")
		return
	}
	out, err := exec.Command(sc, append([]string{"--shell=sh"}, scripts...)...).CombinedOutput()
	if err != nil {
		t.Errorf("shellcheck: %v\n%s", err, out)
	}
}
