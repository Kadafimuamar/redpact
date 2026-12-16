package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/wo658/redpact/internal/api"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/evidence"
)

func TestRunCommands(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
	}{
		{name: "prints version", args: []string{"version"}, wantCode: ExitPassed, wantOut: "1.2.3\n"},
		{name: "rejects missing command", args: nil, wantCode: ExitInput},
		{name: "rejects unknown command", args: []string{"nope"}, wantCode: ExitInput},
		{name: "rejects unknown flag", args: []string{"test", "--fast"}, wantCode: ExitInput},
		{name: "rejects --full with names", args: []string{"test", "--full", "unit"}, wantCode: ExitInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), tt.args, Env{Stdout: &stdout, Stderr: &stderr, Version: "1.2.3", Tester: &fakeTester{}})
			if code != tt.wantCode {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, tt.wantCode, stderr.String())
			}
			if stdout.String() != tt.wantOut {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tt.wantOut)
			}
		})
	}
}

func TestRunSuggestsCorrectionsForTypos(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "transposed command letters", args: []string{"stauts"}, want: "status"},
		{name: "short command", args: []string{"tset"}, want: "test"},
		{name: "test flag", args: []string{"test", "--ful"}, want: "--full"},
		{name: "doctor flag", args: []string{"doctor", "--jsno"}, want: "--json"},
		{name: "result flag with a value", args: []string{"result", "--sumary=example"}, want: "--summary"},
		{name: "setup flag", args: []string{"setup", "apply", "--relpace", "settings.json"}, want: "--replace"},
		{name: "project flag", args: []string{"project", "save", "--relpace", "website"}, want: "--replace"},
		{name: "project check has no replace option", args: []string{"project", "check", "--relpace"}},
		{name: "unrelated command", args: []string{"totally-unrelated"}},
		{name: "unrelated flag", args: []string{"test", "--totally-unrelated"}},
		{name: "unexpected argument", args: []string{"open", "extra"}},
		{name: "schema command", args: []string{"schme"}, want: "schema"},
		{name: "schema name", args: []string{"schema", "settigns"}, want: "settings"},
		{name: "a second schema name", args: []string{"schema", "settings", "stack"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), tt.args, Env{Stdout: &stdout, Stderr: &stderr})
			if code != ExitInput || stdout.Len() != 0 {
				t.Fatalf("exit code = %d, stdout = %q, want exit %d and empty stdout", code, &stdout, ExitInput)
			}
			lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
			if len(lines) < 2 || len(lines) > 3 || !strings.Contains(lines[len(lines)-1], "redpact help") {
				t.Fatalf("want short error and help pointer, got %q", &stderr)
			}
			suggestion := strings.Contains(stderr.String(), "did you mean")
			if tt.want == "" && suggestion ||
				tt.want != "" && !strings.Contains(stderr.String(), "did you mean \""+tt.want+"\"?") {
				t.Fatalf("want suggestion %q, got %q", tt.want, &stderr)
			}
		})
	}
}

func TestRunTestPassesRequest(t *testing.T) {
	tests := []struct {
		args      []string
		wantNames []string
		wantScope config.Scope
	}{
		{args: []string{"test"}, wantScope: config.ScopeChange},
		{args: []string{"test", "--full"}, wantScope: config.ScopeFull},
		{args: []string{"test", "unit", "integration"}, wantNames: []string{"unit", "integration"}, wantScope: config.ScopeChange},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			tester := &fakeTester{answer: passed()}
			var stdout, stderr bytes.Buffer
			Run(context.Background(), tt.args, Env{Dir: "/repo/sub", Stdout: &stdout, Stderr: &stderr, Tester: tester})
			want := api.TestRequest{Dir: "/repo/sub", Names: tt.wantNames, Scope: tt.wantScope}
			if !reflect.DeepEqual(tester.req, want) {
				t.Fatalf("request = %+v, want %+v", tester.req, want)
			}
		})
	}
}

func TestRunTestLogsProgressToStderr(t *testing.T) {
	tester := &fakeTester{
		answer: passed(),
		progress: func(p func(evidence.Event)) {
			p(evidence.Event{Type: evidence.RunStarted})
			p(evidence.Event{Type: evidence.TestStarted, Test: "unit", Command: "go test"})
			p(evidence.Event{Type: evidence.TestLog, Test: "unit", Text: "ok  example.com/calc\n"})
			p(evidence.Event{Type: evidence.TestFinished, Test: "unit", Result: "passed"})
		},
	}
	var stdout, stderr bytes.Buffer
	Run(context.Background(), []string{"test"}, Env{Stdout: &stdout, Stderr: &stderr, Tester: tester})
	want := "redpact: unit: go test\nok  example.com/calc\nredpact: unit: passed\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

// The answer is printed as it came; whether the run passed, or its error
// code, sets the exit code.
func TestRunTestPrintsTheAnswer(t *testing.T) {
	failed := passed()
	failedInfo := *failed.Info
	failedInfo.Result = evidence.ResultFailed
	failed.Info = &failedInfo
	running := passed()
	runningInfo := *running.Info
	runningInfo.Status = evidence.StatusRunning
	running.Info = &runningInfo
	tests := []struct {
		name     string
		answer   api.TestOutput
		wantCode int
	}{
		{name: "passed", answer: passed(), wantCode: ExitPassed},
		{name: "failed", answer: failed, wantCode: ExitFailed},
		{name: "not finished", answer: running, wantCode: ExitFailed},
		{name: "not set up", answer: api.TestOutput{Error: &api.Problem{Code: "not_setup", Message: "no settings"}}, wantCode: ExitInput},
		{name: "no such test", answer: api.TestOutput{Error: &api.Problem{Code: "no_tests_matched", Message: "nope"}}, wantCode: ExitInput},
		{name: "git cannot run", answer: api.TestOutput{Error: &api.Problem{Code: "git_missing", Message: "git cannot run"}}, wantCode: ExitEnv},
		{name: "the runtime failed", answer: api.TestOutput{Error: &api.Problem{Code: "internal", Message: "disk on fire"}}, wantCode: ExitEnv},
		{name: "interrupted", answer: api.Interrupted("r1", "LINK"), wantCode: ExitInterrupted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"test"}, Env{Stdout: &stdout, Stderr: &stderr, Tester: &fakeTester{answer: tt.answer}})
			if code != tt.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tt.wantCode)
			}
			want, err := json.Marshal(tt.answer)
			if err != nil {
				t.Fatal(err)
			}
			assertJSON(t, stdout.Bytes(), string(want))
		})
	}
}

// A tester that gives no answer, such as a runtime that cannot be reached
// or a Ctrl-C before the runtime confirmed a run, still prints one.
func TestRunTestWithoutAnAnswer(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name     string
		ctx      context.Context
		err      error
		wantCode int
		want     api.TestOutput
	}{
		{name: "unreachable", ctx: context.Background(), err: errors.New("cannot reach the runtime"), wantCode: ExitEnv, want: api.TestRefusal(errors.New("cannot reach the runtime"))},
		{name: "a coded error", ctx: context.Background(), err: codedError{code: "runtime_mismatch", message: "old"}, wantCode: ExitEnv, want: api.TestRefusal(codedError{code: "runtime_mismatch", message: "old"})},
		{name: "interrupted", ctx: canceled, err: context.Canceled, wantCode: ExitInterrupted, want: api.Interrupted("", "")},
		{name: "an error that lost the cancellation", ctx: canceled, err: errors.New("cannot reach the runtime"), wantCode: ExitInterrupted, want: api.Interrupted("", "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(tt.ctx, []string{"test"}, Env{Stdout: &stdout, Stderr: &stderr, Tester: &fakeTester{err: tt.err}})
			if code != tt.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tt.wantCode)
			}
			want, err := json.Marshal(tt.want)
			if err != nil {
				t.Fatal(err)
			}
			assertJSON(t, stdout.Bytes(), string(want))
		})
	}
}

func passed() api.TestOutput {
	return api.TestOutput{
		OK:    true,
		Info:  &evidence.Info{ID: "r1", Worktree: "/repo", Status: evidence.StatusFinished, Result: evidence.ResultPassed, Verdict: evidence.Verdict{State: evidence.StateReady, Reasons: []evidence.Reason{}}},
		Tests: []evidence.Test{{Name: "unit", Mode: "in-process", Command: "go test", Status: evidence.StatusFinished, Result: "passed"}},
		Link:  "LINK",
	}
}

type fakeTester struct {
	answer   api.TestOutput
	err      error
	progress func(func(evidence.Event))
	req      api.TestRequest
}

func (f *fakeTester) Test(_ context.Context, req api.TestRequest, progress func(evidence.Event)) (api.TestOutput, error) {
	f.req = req
	if f.progress != nil {
		f.progress(progress)
	}
	return f.answer, f.err
}

func TestServiceCommands(t *testing.T) {
	var served, opened int
	env := Env{
		Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
		Serve: func(context.Context) error { served++; return nil },
		Open:  func(context.Context) error { opened++; return errors.New("no browser") },
	}
	if code := Run(context.Background(), []string{"serve"}, env); code != ExitPassed || served != 1 {
		t.Fatalf("serve: exit %d, calls %d", code, served)
	}
	if code := Run(context.Background(), []string{"open"}, env); code != ExitEnv || opened != 1 {
		t.Fatalf("open: exit %d, calls %d; want exit 3 after the error", code, opened)
	}
	if code := Run(context.Background(), []string{"serve", "x"}, env); code != ExitInput {
		t.Fatalf("serve x: exit %d, want 2", code)
	}
}

func TestCommandHelpPrintsOnlyThatCommand(t *testing.T) {
	for _, name := range usageOrder {
		var stdout, stderr bytes.Buffer
		code := Run(context.Background(), []string{name, "--help"}, Env{Stdout: &stdout, Stderr: &stderr})
		if code != ExitPassed {
			t.Fatalf("%s --help: exit code = %d, want %d (stderr %q)", name, code, ExitPassed, stderr.String())
		}
		if got := strings.TrimSuffix(stdout.String(), "\n"); got != usageBlocks[name] {
			t.Errorf("%s --help printed\n%s\nwant\n%s", name, got, usageBlocks[name])
		}
		if stderr.Len() != 0 {
			t.Errorf("%s --help wrote to stderr: %q", name, stderr.String())
		}
	}
}

func TestCommandHelpAcceptsShortFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"env", "-h"}, Env{Stdout: &stdout, Stderr: &stderr}); code != ExitPassed {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, ExitPassed, stderr.String())
	}
	if !strings.Contains(stdout.String(), "env unset <name>") {
		t.Errorf("env -h printed %q", stdout.String())
	}
}

// The full usage joins the same blocks the command help prints, and each
// command's lines stay together: test, test --full and test <name>.
func TestUsageJoinsBlocksInOrder(t *testing.T) {
	var stdout bytes.Buffer
	Run(context.Background(), []string{"help"}, Env{Stdout: &stdout})
	got := stdout.String()
	if !strings.Contains(got, usageText()) {
		t.Fatalf("help printed\n%s\nwant it to contain\n%s", got, usageText())
	}
	testLine, fullLine := strings.Index(got, "  test  "), strings.Index(got, "  test --full")
	exploreLine := strings.Index(got, "  explore start")
	if testLine < 0 || fullLine < 0 || exploreLine < 0 {
		t.Fatalf("help is missing a line:\n%s", got)
	}
	if fullLine < testLine || exploreLine < fullLine {
		t.Errorf("explore sits between the test lines:\n%s", got)
	}
}

// A value that reads --help or -h, such as a request body, is data: the
// command runs instead of printing its usage.
func TestHelpFlagInAValueIsNotAHelpRequest(t *testing.T) {
	tests := []struct {
		name    string
		command string
		args    []string
		want    bool
	}{
		{name: "help", command: "test", args: []string{"--help"}, want: true},
		{name: "short flag", command: "test", args: []string{"-h"}, want: true},
		{name: "after another flag", command: "test", args: []string{"--full", "--help"}, want: true},
		{name: "request body", command: "explore", args: []string{"curl", "-d", "--help", "http://localhost:8080/"}, want: false},
		{name: "request json body", command: "explore", args: []string{"curl", "--json", "--help", "http://localhost:8080/"}, want: false},
		{name: "header value", command: "explore", args: []string{"curl", "-H", "-h", "http://localhost:8080/"}, want: false},
		{name: "summary text", command: "result", args: []string{"--summary", "--help"}, want: false},
		{name: "note text", command: "explore", args: []string{"finish", "--note", "-h"}, want: false},
		{name: "doctor switch", command: "doctor", args: []string{"--json", "--help"}, want: true},
		{name: "after end of flags", command: "test", args: []string{"--", "--help"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasHelpFlag(tt.command, tt.args); got != tt.want {
				t.Fatalf("hasHelpFlag(%q, %q) = %t, want %t", tt.command, tt.args, got, tt.want)
			}
		})
	}
}

// A boolean --json before --help still asks for the doctor's lines.
func TestDoctorJSONHelpPrintsTheCommandsUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"doctor", "--json", "--help"}, Env{Stdout: &stdout, Stderr: &stderr}); code != ExitPassed {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, ExitPassed, stderr.String())
	}
	if !strings.Contains(stdout.String(), "doctor [--json]") {
		t.Errorf("printed no doctor usage:\n%s", stdout.String())
	}
}

// A request body of --help reaches the command instead of printing usage.
func TestRequestBodyThatReadsHelpRunsTheCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	var got []string
	env := Env{
		Stdout: &stdout,
		Stderr: &stderr,
		Explore: func(_ context.Context, _ string, args []string, _ io.Writer) error {
			got = args
			return nil
		},
	}

	args := []string{"explore", "curl", "-d", "--help", "http://localhost:8080/"}
	if code := Run(context.Background(), args, env); code != ExitPassed {
		t.Fatalf("exit code = %d, want %d (stderr %q)", code, ExitPassed, stderr.String())
	}
	if strings.Contains(stdout.String(), "explore start") {
		t.Errorf("printed the explore usage for a request body:\n%s", stdout.String())
	}
	if want := args[1:]; !reflect.DeepEqual(got, want) {
		t.Errorf("command got %q, want %q", got, want)
	}
}

// An unknown flag is still an input error, not a help request.
func TestUnknownFlagIsStillAnError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"test", "--nope"}, Env{Stdout: &stdout, Stderr: &stderr}); code != ExitInput {
		t.Fatalf("exit code = %d, want %d", code, ExitInput)
	}
	stdout.Reset()
	if code := Run(context.Background(), []string{"nonesuch", "--help"}, Env{Stdout: &stdout, Stderr: &stderr}); code != ExitInput {
		t.Fatalf("unknown command with --help: exit code = %d, want %d", code, ExitInput)
	}
}
