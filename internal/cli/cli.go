// Package cli is the redpact command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/wo658/redpact/internal/api"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/evidence"
)

// Exit codes shared with agents.
const (
	ExitPassed = 0
	ExitFailed = 1
	ExitInput  = 2
	ExitEnv    = 3
	// ExitInterrupted is what shells report for a command stopped by Ctrl-C
	// (128 + SIGINT), kept apart from a failed test.
	ExitInterrupted = 130
)

// Tester runs tests as a recorded run, in the runtime or in this process,
// passing the run's events to progress, and answers what `redpact test`
// prints. An error means no answer came, such as a runtime that could not
// be reached.
type Tester interface {
	Test(ctx context.Context, req api.TestRequest, progress func(evidence.Event)) (api.TestOutput, error)
}

// Env is what the command line needs from the process that runs it.
type Env struct {
	Explore   func(context.Context, string, []string, io.Writer) error
	Dir       string
	Stdout    io.Writer
	Stderr    io.Writer
	Version   string
	Tester    Tester
	Connector Connector
	// Scanner guesses test commands in this process.
	Scanner Scanner
	// Setup checks and writes settings.
	Setup Setup
	// Projects drafts, checks, keeps and saves projects' service lists.
	Projects Projects
	// Diagrams hands projects' architecture diagrams to the runtime.
	Diagrams Diagrammer
	// ReadFile reads a file the user named on the command line.
	ReadFile func(path string) ([]byte, error)
	// Environ is the process environment, passed to commands Redpact runs
	// in this process.
	Environ []string
	// Serve runs the runtime until it is asked to stop.
	Serve func(ctx context.Context) error
	// Open opens the web UI in a browser.
	Open func(ctx context.Context) error
	// Doctor checks the machine for what Redpact needs.
	Doctor Doctor
	// Reporter reaches work reports through the runtime.
	Reporter Reporter
	// Status asks the runtime what `redpact status` prints.
	Status StatusSource
	// Releaser removes a worktree's workspace volume; nil
	// when this machine has no data folder.
	Releaser Releaser
	// BaseApps reaches repositories' base branch apps; nil when this
	// machine has no data folder.
	BaseApps BaseApps
	// Vault keeps the local values of each repository.
	Vault Vault
	// Updater installs newer published builds; nil when this build has
	// none to follow.
	Updater Updater
	// ReadSecret reads one value from standard input, asking for it with
	// echo off on a terminal.
	ReadSecret func(prompt string) (string, error)
	// ReportStyle returns how work reports are written for the worktree
	// containing dir, the repository's settings over the machine's;
	// nil means the defaults. `redpact context` reads it in this process.
	ReportStyle func(ctx context.Context, dir string) config.Report
	// Instructions returns the person's instructions for the worktree
	// containing dir; nil adds nothing.
	Instructions func(ctx context.Context, dir string) string
}

const usageHeader = `usage: redpact <command>

commands:
`

// usageOrder lists the commands in the order `redpact help` shows them.
var usageOrder = []string{
	"connect", "setup", "project", "status", "doctor", "test", "explore",
	"result", "release", "app", "env", "context", "schema", "open", "serve",
	"update", "version",
}

// usageBlocks holds each command's lines under the first word that runs it.
// `redpact help` joins them and `redpact <command> --help` prints one, so
// the two cannot drift apart.
var usageBlocks = map[string]string{
	"connect": `  connect          connect this repository: install the agent skill in it`,
	"setup": `  setup scan       guess test commands from the build files, as JSON
  setup check <file>
                   run every test of proposed settings once and report
  setup apply <file> [--accept-failed] [--replace]
                   write checked settings to .redpact/settings.json`,
	"project": `  project scan [<dir>...]
                   read the repositories in dirs and draft a project's
                   service list from their Compose files, as JSON
  project check <file>
                   validate a proposed service list on this machine
  project apply <file> [--replace]
                   keep a checked list on this machine
  project save <name> [--replace]
                   write a kept list to this repository's
                   .redpact/stack.json, to commit
  project diagram <file.html>
                   keep a self-contained HTML page as the architecture
                   diagram of this repository's project`,
	"status": `  status           print the worktree's setup, report and next step as JSON`,
	"doctor": `  doctor [--json]  check git, test tools, Docker and agent CLIs, and say
                   how to install what is missing`,
	"test": `  test             run the tests the worktree's changes touch and print the
                   verdict as JSON
  test --full      run every default test; only this can make the verdict ready
  test <name>...   run the named tests`,
	"explore": `  explore start <title> | curl [options] URL | finish [--result pass|fail|observed] [--note text]
                   record exploratory HTTP requests in the Tests tab`,
	"result": `  result [--summary <text> | --summary-file <path>]
                   print the worktree's work report as JSON, after
                   submitting your summary of the work when one is given`,
	"release": `  release          remove the worktree's containers and workspace volume`,
	"app": `  app [start|stop] print, start or stop the repository's app running in
                   a container at the tip of its base branch`,
	"env": `  env set <name>   keep a value for this repository's tests on this
                   machine, read from standard input
  env list         print the names of this repository's local values
  env unset <name> remove a local value`,
	"context": `  context          print the version, the contract the entry skill
                   checks, the report settings and the person's
                   instructions for this worktree`,
	"schema": `  schema [settings|config|stack]
                   print the JSON Schema of .redpact/settings.json, the
                   machine's config.json or a project's stack.json, or
                   list their names`,
	"open":  `  open             open the web UI in a browser`,
	"serve": `  serve            run the runtime (started for you by test and open)`,
	"update": `  update [--check] install the newest build of main, or with --check only
                   say whether there is one`,
	"version": `  version          print the version`,
}

// usageText is every command's lines, in usageOrder.
func usageText() string {
	var b strings.Builder
	b.WriteString(usageHeader)
	for i, name := range usageOrder {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(usageBlocks[name])
	}
	return b.String()
}

var usage = usageText()

// InputError is a command's mistake the caller can fix, such as a wrong
// argument or the wrong folder: it exits 2.
type InputError struct{ Err error }

func (e InputError) Error() string { return e.Err.Error() }
func (e InputError) Unwrap() error { return e.Err }

// Run runs one command and returns the process exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if len(args) > 0 && hasHelpFlag(args[0], args[1:]) {
		if block, ok := usageBlocks[args[0]]; ok {
			fmt.Fprintln(env.Stdout, block)
			return ExitPassed
		}
	}
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, usage)
		return ExitInput
	}
	switch args[0] {
	case "explore":
		if env.Explore == nil {
			fmt.Fprintln(env.Stderr, "exploration storage unavailable")
			return ExitEnv
		}
		// stdout carries the response body, so errors stay plain text on
		// stderr; the exit code still tells input problems apart.
		if err := env.Explore(ctx, env.Dir, args[1:], env.Stdout); err != nil {
			fmt.Fprintln(env.Stderr, err)
			if errors.As(err, new(InputError)) {
				return ExitInput
			}
			return ExitFailed
		}
		return ExitPassed
	case "version", "--version":
		fmt.Fprintln(env.Stdout, env.Version)
		return ExitPassed
	case "test":
		return test(ctx, args[1:], env)
	case "result":
		return result(ctx, args[1:], env)
	case "connect":
		return connect(ctx, args[1:], env)
	case "setup":
		return setupCommand(ctx, args[1:], env)
	case "project":
		return projectCommand(ctx, args[1:], env)
	case "doctor":
		return doctor(ctx, args[1:], env)
	case "status":
		return status(ctx, args[1:], env)
	case "context":
		return contextCommand(ctx, args[1:], env)
	case "schema":
		return schemaCommand(args[1:], env)
	case "env":
		return envCommand(ctx, args[1:], env)
	case "release":
		return release(ctx, args[1:], env)
	case "app":
		return appCommand(ctx, args[1:], env)
	case "update":
		return updateCommand(ctx, args[1:], env)
	case "serve", "open":
		return service(ctx, args, env)
	case "help", "-h", "--help":
		fmt.Fprintln(env.Stdout, usage)
		return ExitPassed
	default:
		return argumentError(env.Stderr, "redpact", "unknown command", args[0], commandNames...)
	}
}

// commandFlagValues holds, for each command that has any, the flags that take
// the next token as their value, so a value that reads --help or -h is data,
// not a help request. The keys are per command, and per subcommand where the
// value belongs to that subcommand alone: `--json` is curl's request body in
// `explore`, and a plain switch in `doctor`.
var commandFlagValues = map[string]map[string]bool{
	"explore curl": {
		"-X": true, "--request": true,
		"-H": true, "--header": true,
		"-d": true, "--data": true, "--data-raw": true, "--json": true,
	},
	"explore finish": {"--result": true, "--note": true},
	"result":         {"--summary": true, "--summary-file": true},
}

// hasHelpFlag says whether the flags ask for a command's usage. A flag's value
// is skipped, so `explore curl -d '--help' URL` sends its request, and only
// the flags of the command that follows are read.
func hasHelpFlag(command string, args []string) bool {
	values := commandFlagValues[command]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if sub, ok := commandFlagValues[command+" "+arg]; ok {
			values = sub
			continue
		}
		switch {
		case arg == "--":
			return false
		case arg == "--help" || arg == "-h":
			return true
		case values[arg]:
			i++
		}
	}
	return false
}

func test(ctx context.Context, args []string, env Env) int {
	sc := config.ScopeChange
	var names []string
	for _, arg := range args {
		switch {
		case arg == "--full":
			sc = config.ScopeFull
		case strings.HasPrefix(arg, "-"):
			return argumentError(env.Stderr, "redpact test", "unknown flag", arg, "--full")
		default:
			names = append(names, arg)
		}
	}
	if sc == config.ScopeFull && len(names) > 0 {
		fmt.Fprintf(env.Stderr, "redpact test: --full runs every default test; pass no test names with it\n%s\n", usage)
		return ExitInput
	}
	out, err := env.Tester.Test(ctx, api.TestRequest{Dir: env.Dir, Names: names, Scope: sc}, printer(env.Stderr))
	switch {
	case err != nil && (ctx.Err() != nil || errors.Is(err, context.Canceled)):
		// No run was confirmed, or the tester would have answered.
		out = api.Interrupted("", "")
	case err != nil:
		out = api.TestRefusal(err)
	}
	printJSON(env, out)
	switch {
	case out.Error != nil && out.Error.Code == "interrupted":
		return ExitInterrupted
	case out.Error != nil:
		return exitFor(out.Error.Code)
	case out.Passed():
		return ExitPassed
	}
	return ExitFailed
}

func service(ctx context.Context, args []string, env Env) int {
	if len(args) > 1 {
		return argumentError(env.Stderr, "redpact "+args[0], "unexpected argument", args[1])
	}
	run := env.Serve
	if args[0] == "open" {
		run = env.Open
	}
	if run == nil {
		fmt.Fprintf(env.Stderr, "redpact %s: not available in this build\n", args[0])
		return ExitEnv
	}
	if err := run(ctx); err != nil {
		fmt.Fprintf(env.Stderr, "redpact %s: %v\n", args[0], err)
		return ExitEnv
	}
	return ExitPassed
}

type errorOut struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// envCodes are the error codes that mean an environment problem (exit 3);
// the others are input problems the caller can fix (exit 2).
var envCodes = []string{"git_missing", "docker_unavailable", "runtime_mismatch", "internal"}

// exitFor is the exit code of an answer's error code.
func exitFor(code string) int {
	if slices.Contains(envCodes, code) {
		return ExitEnv
	}
	return ExitInput
}

// printer prints progress and command output for a person or agent
// watching the terminal; stdout stays reserved for the JSON result.
func printer(w io.Writer) func(evidence.Event) {
	return func(e evidence.Event) {
		switch e.Type {
		case evidence.TestStarted:
			fmt.Fprintf(w, "redpact: %s: %s\n", e.Test, e.Command)
		case evidence.TestLog:
			_, _ = io.WriteString(w, e.Text)
		case evidence.TestFinished:
			fmt.Fprintf(w, "redpact: %s: %s\n", e.Test, e.Result)
		}
	}
}
