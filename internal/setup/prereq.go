package setup

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Level is how a check ended.
type Level string

const (
	LevelOK      Level = "ok"
	LevelError   Level = "error"
	LevelWarning Level = "warning"
)

// Kind is what a check looks at.
type Kind string

const (
	KindGit    Kind = "git"
	KindTool   Kind = "tool"
	KindDocker Kind = "docker"
	KindAgent  Kind = "agent"
)

// Check is one line of the report.
type Check struct {
	Name    string   `json:"name"`
	Kind    Kind     `json:"kind"`
	Level   Level    `json:"level"`
	Version string   `json:"version,omitempty"`
	Path    string   `json:"path,omitempty"`
	Detail  string   `json:"detail,omitempty"`
	UsedBy  []string `json:"usedBy,omitempty"`
	Install string   `json:"install,omitempty"`
}

// Report is every check; OK is false when any check is an Error.
type Report struct {
	OK     bool    `json:"ok"`
	Checks []Check `json:"checks"`
	// Unchecked says why the test programs were not checked, if they
	// were not.
	Unchecked string `json:"unchecked,omitempty"`
}

// Platform is the machine install hints are written for.
type Platform struct {
	OS string
	// Managers are the package managers found, of brew, apt-get, dnf and
	// pacman.
	Managers []string
}

// Probe is what looking for a program found. Path is empty when it is not
// on PATH; Err is set when it is there but would not run.
type Probe struct {
	Path   string
	Output string
	Err    string
}

// Use is a program and the tests whose commands call it.
type Use struct {
	Program string
	UsedBy  []string
}

// ToolFact is a test program and where it was found.
type ToolFact struct {
	Use
	Probe Probe
}

// DockerFact is the engine that answered, or why none did.
type DockerFact struct {
	Addr string
	Err  string
}

// Facts are what the shell found on the machine.
type Facts struct {
	Platform Platform
	Git      Probe
	Tools    []ToolFact
	Docker   DockerFact
	// Agents maps claude and codex to where they were found.
	Agents map[string]Probe
	// SettingsProblem says why test programs were not checked.
	SettingsProblem string
}

// MinGit is the oldest git Redpact works with. The floor is set by
// `checkout --detach --end-of-options` (internal/git): git before 2.43.1
// leaves --end-of-options in the argument list and fails with
// "--detach does not take a path argument". Everything else Redpact runs
// is older: `merge-tree --write-tree` needs 2.38, the for-each-ref
// %(ahead-behind:) atom needs 2.41, and `rev-parse --path-format`
// needs 2.31.
var MinGit = [3]int{2, 43, 1}

// AgentNames are the agent CLIs Redpact can start.
var AgentNames = []string{"claude", "codex"}

// Managers are the package managers install hints know, in the order they
// are preferred.
var Managers = []string{"brew", "apt-get", "dnf", "pacman"}

const (
	dockerMac    = "Install or start a Docker engine: Docker Desktop, OrbStack or colima."
	dockerLinux  = "Install Docker Engine (https://docs.docker.com/engine/install/) and start it."
	agentInstall = "Install Claude Code (npm install -g @anthropic-ai/claude-code) or Codex (npm install -g @openai/codex)."
)

// shellWords are builtins and keywords: features of the shell, not
// programs to install.
var shellWords = map[string]bool{
	"cd": true, "export": true, "set": true, "unset": true, ".": true, "source": true,
	"true": true, "false": true, ":": true, "test": true, "[": true, "echo": true,
	"if": true, "then": true, "else": true, "fi": true, "for": true, "do": true, "done": true,
	"while": true, "!": true, "(": true, ")": true, "{": true, "}": true,
}

// prefixes run the program after them.
var prefixes = map[string]bool{"env": true, "exec": true, "command": true, "time": true, "nice": true}

var (
	separators = regexp.MustCompile(`&&|\|\||[;|&\n]`)
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// Programs returns the programs a command line calls, in order and without
// repeats. Paths such as ./gradlew are project files and shell builtins are
// not programs, so neither is returned. It reads the line word by word and
// does not parse quoting; it only feeds install hints.
func Programs(command string) []string {
	var out []string
	for _, part := range separators.Split(command, -1) {
		name := program(strings.Fields(part))
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func program(words []string) string {
	for _, w := range words {
		switch {
		case assignment.MatchString(w), prefixes[w], strings.HasPrefix(w, "-"):
			continue
		case shellWords[w], strings.Contains(w, "/"):
			return ""
		default:
			return w
		}
	}
	return ""
}

// Uses groups the programs of named test commands, sorted by program, each
// with the sorted names of the tests that call it.
func Uses(commands map[string]string) []Use {
	byProgram := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(commands)) {
		for _, p := range Programs(commands[name]) {
			byProgram[p] = append(byProgram[p], name)
		}
	}
	var out []Use
	for _, p := range slices.Sorted(maps.Keys(byProgram)) {
		out = append(out, Use{Program: p, UsedBy: byProgram[p]})
	}
	return out
}

// recipe is how to install a program. Package names are per manager; mac
// is the way on macOS without Homebrew; command works everywhere and wins.
type recipe struct {
	brew, apt, dnf, pacman string
	mac                    string
	url                    string
	command                string
}

func same(pkg string) recipe { return recipe{brew: pkg, apt: pkg, dnf: pkg, pacman: pkg} }

var recipes = map[string]recipe{
	"git":     withMac(same("git"), "xcode-select --install"),
	"make":    withMac(same("make"), "xcode-select --install"),
	"go":      {brew: "go", apt: "golang-go", dnf: "golang", pacman: "go", url: "https://go.dev/dl/"},
	"node":    nodeRecipe,
	"npm":     nodeRecipe,
	"npx":     nodeRecipe,
	"pnpm":    {command: "corepack enable pnpm"},
	"yarn":    {command: "corepack enable yarn"},
	"bun":     {brew: "oven-sh/bun/bun", url: "https://bun.sh"},
	"cargo":   {url: "https://rustup.rs"},
	"rustc":   {url: "https://rustup.rs"},
	"uv":      {brew: "uv", url: "https://docs.astral.sh/uv/"},
	"python":  pythonRecipe,
	"python3": pythonRecipe,
	"pytest":  {command: "python3 -m pip install pytest"},
	"gradle":  same("gradle"),
	"mvn":     same("maven"),
}

var (
	nodeRecipe   = recipe{brew: "node", apt: "nodejs npm", dnf: "nodejs", pacman: "nodejs npm", url: "https://nodejs.org"}
	pythonRecipe = recipe{brew: "python", apt: "python3", dnf: "python3", pacman: "python"}
)

func withMac(r recipe, mac string) recipe {
	r.mac = mac
	return r
}

// Install is one way to install program on the platform.
func Install(program string, p Platform) string {
	r, known := recipes[program]
	if !known {
		return fmt.Sprintf("Install %s and make sure it is on PATH.", program)
	}
	if r.command != "" {
		return r.command
	}
	has := func(m string) bool { return slices.Contains(p.Managers, m) }
	if p.OS == "darwin" {
		switch {
		case r.brew != "" && has("brew"):
			return "brew install " + r.brew
		case r.mac != "":
			return r.mac
		case r.url != "":
			return "See " + r.url
		case r.brew != "":
			return "Install Homebrew (https://brew.sh), then run: brew install " + r.brew
		}
	}
	linux := []struct{ manager, pkg, command string }{
		{"apt-get", r.apt, "sudo apt-get install -y "},
		{"dnf", r.dnf, "sudo dnf install -y "},
		{"pacman", r.pacman, "sudo pacman -S --noconfirm "},
	}
	for _, l := range linux {
		if p.OS != "darwin" && l.pkg != "" && has(l.manager) {
			return l.command + l.pkg
		}
	}
	if r.url != "" {
		return "See " + r.url
	}
	return fmt.Sprintf("Install %s with your package manager and make sure it is on PATH.", program)
}

// Diagnose turns facts into a report.
func Diagnose(f Facts) Report {
	checks := []Check{gitCheck(f.Git, f.Platform)}
	for _, t := range f.Tools {
		checks = append(checks, toolCheck(t, f.Platform))
	}
	checks = append(checks, dockerCheck(f.Docker, f.Platform), agentCheck(f.Agents))

	r := Report{OK: true, Checks: checks}
	for _, c := range checks {
		if c.Level == LevelError {
			r.OK = false
		}
	}
	r.Unchecked = f.SettingsProblem
	return r
}

func gitCheck(p Probe, platform Platform) Check {
	c := Check{Name: "git", Kind: KindGit, Path: p.Path}
	fail := func(detail string) Check {
		c.Level, c.Detail, c.Install = LevelError, detail, Install("git", platform)
		return c
	}
	switch {
	case p.Path == "":
		return fail("not found on PATH")
	case p.Err != "":
		return fail("cannot run: " + p.Err)
	}
	version, major, minor, patch, ok := gitVersion(p.Output)
	if !ok {
		c.Level, c.Detail = LevelWarning, fmt.Sprintf("cannot read the version from %q", p.Output)
		return c
	}
	c.Version = version
	if major < MinGit[0] || (major == MinGit[0] && (minor < MinGit[1] || (minor == MinGit[1] && patch < MinGit[2]))) {
		return fail(fmt.Sprintf("%d.%d.%d or later is needed", MinGit[0], MinGit[1], MinGit[2]))
	}
	c.Level = LevelOK
	return c
}

var gitVersionLine = regexp.MustCompile(`^git version ((\d+)\.(\d+)(?:\.(\d+))?[0-9A-Za-z.\-]*)`)

// gitVersion reads `git version` output such as "git version 2.39.5 (Apple
// Git-154)".
func gitVersion(out string) (version string, major, minor, patch int, ok bool) {
	m := gitVersionLine.FindStringSubmatch(strings.TrimSpace(out))
	if m == nil {
		return "", 0, 0, 0, false
	}
	major, _ = strconv.Atoi(m[2])
	minor, _ = strconv.Atoi(m[3])
	patch, _ = strconv.Atoi(m[4])
	return m[1], major, minor, patch, true
}

func toolCheck(t ToolFact, platform Platform) Check {
	c := Check{Name: t.Program, Kind: KindTool, Level: LevelOK, Path: t.Probe.Path, UsedBy: t.UsedBy}
	if t.Probe.Path == "" {
		c.Level, c.Detail, c.Install = LevelError, "not found on PATH", Install(t.Program, platform)
	}
	return c
}

func dockerCheck(d DockerFact, platform Platform) Check {
	c := Check{Name: "docker", Kind: KindDocker, Level: LevelOK, Detail: d.Addr}
	if d.Err == "" {
		return c
	}
	c.Level, c.Detail, c.Install = LevelWarning, d.Err, dockerLinux
	if platform.OS == "darwin" {
		c.Install = dockerMac
	}
	return c
}

func agentCheck(agents map[string]Probe) Check {
	c := Check{Name: "agent", Kind: KindAgent}
	var found []string
	for _, name := range AgentNames {
		if agents[name].Path != "" {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		c.Level, c.Detail, c.Install = LevelWarning, "neither claude nor codex is on PATH", agentInstall
		return c
	}
	c.Level, c.Detail = LevelOK, strings.Join(found, ", ")
	return c
}
