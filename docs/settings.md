---
title: Settings
description: What .redpact/settings.json declares, the services tests use, local values and your own agent instructions.
---

A repository's Redpact settings live in `.redpact/settings.json` at its root
and are committed. Your coding agent writes them through `redpact setup`
after Redpact has run them once and you agreed (see
[Connect a repository](./connect.md)). You can read and change them by hand,
but to change them safely, ask the agent and let `redpact setup check` run
the result.

This page explains the concepts. The complete list of keys, their types and
defaults is in the JSON Schema:
[`schema/settings.schema.json`](../schema/settings.schema.json), which
`redpact schema settings` prints for the installed version; point your editor
at a saved copy if you want completion. Unknown keys are rejected, and
the schema the installed binary prints is exactly what that version
supports.

## A small example

```json
{
  "tests": {
    "unit": {"mode": "in-process", "command": "go test ./..."},
    "lint": {"mode": "in-process", "command": "golangci-lint run ./..."},
    "db": {
      "mode": "in-process",
      "command": "./gradlew integrationTest --console=plain",
      "uses": ["mysql"],
      "results": {"format": "junit", "path": "build/test-results/integrationTest/*.xml"},
      "timeout": "10m"
    }
  },
  "default": ["unit", "lint", "db"],
  "workspace": {"image": "eclipse-temurin:21-jdk", "cache": ["/root/.gradle"]}
}
```

## Tests

`tests` maps a name to a check. The name is only a label for people and
agents. Tests, linters, formatters and builds all fit: anything that exits 0
when it passes.

- `command` is a shell command, run in `dir` (the worktree root by default).
  Exit code 0 means passed, any other code means failed, so write commands
  that exit non-zero on failure: no `|| true`, and no pipe such as `| tee`,
  which reports only its last command.
- `mode` is `in-process` (the tests call the code directly) or
  `out-of-process` (Redpact starts the app and the tests reach it from
  outside). Always write it.
- `timeout` stops the command and everything it started, 30 minutes by
  default.
- `paths` lists globs of the files a test checks. `redpact test` skips the
  test when no changed file matches.
- `changeCommand` replaces `command` in `redpact test`, so the project's own
  tool can run only the cases the changes touch. `redpact test --full`
  always runs `command`.
- `results` says where the command writes per-case results (`junit`,
  `go-json` or `vitest-json`), so failures are named and compared case by
  case. Results never change whether a test passed.
- `env.passthrough` and `env.set` add environment variables beyond the
  built-in allow list.

`default` lists the tests a run covers when no names are given. Without it,
every in-process test is a default test.

Every command also gets `REDPACT_SCOPE` (`change`, `full` or `named`),
`REDPACT_BASE` (the commit where the branch left the base branch) and
`REDPACT_CHANGED_FILES` (a file listing the changed paths).

## Workspace: host or container

`workspace` decides where the tests run.

- An object runs every test in a container from `image`, on a workspace
  volume that belongs to the worktree. Worktree files are synced into
  `/workspace` by diff, so build output stays between runs. `cache` keeps
  paths such as `/root/.gradle` in volumes the repository's worktrees share;
  `include` copies files Git ignores that the tests need; `docker: true` lets
  tests start containers themselves.
- `null` runs the tests on this machine.

New setup chooses an image from the build files and saves it when you leave
`workspace` out. By default (`keep: "session"`) the workspace and its
service containers stay up after a run so a reviewer can use them; they
stop after `idle` (30 minutes by default) and start again on the next run.
`keep: "run"` removes them when each run ends. `redpact release` removes a
worktree's containers and volume early.

## Services

A test that needs a database, a broker or an app names it in `uses`:

```json
"uses": ["mysql", "api", "llm=mock"]
```

`redpact test` starts what the test names before its command and passes each
service's address as variables, such as `MYSQL_HOST`, `MYSQL_PORT` and, for
an app, `API_URL`. `name=variant` picks a variant of an external service.

The names come from a **project**: a set of repositories and one list of
services that any of their tests can name. A service comes from a Compose
file one of the repositories already has, from an image, from an address
Redpact does not start, or from one of the repositories' apps. Your agent
sets it up through `redpact project scan`, `check` and `apply`, and
`redpact project save <name>` writes it to `.redpact/stack.json` to commit.
The list's format is in
[`schema/stack.schema.json`](../schema/stack.schema.json)
(`redpact schema stack`).

A repository whose app another test needs describes how to build and start
it under `app` in its settings. A container service can start from seeded
data with a `snapshot`. The redpact skill explains both.

### The base branch app

A repository with both `app` and `workspace` in its settings can keep its
app running at the tip of its base branch, to compare a change with or to
look at before review. Start it with **Start base app** on the app's row
under **Infrastructure → Services**, or with `redpact app start` in any of
the repository's worktrees; `redpact app` prints its state and address and
`redpact app stop` stops it.

Redpact runs it in a container from the base branch's own `workspace`
image, builds and starts it with the base branch's `app` settings, and
starts the services its project entry `uses` beside it. The app listens on
`PORT` (8080 in the container), published on a free port of this machine.
When the base branch moves, Redpact prepares the new tip next to the
running app and swaps them once the new one answers; a commit that fails
leaves the older app running and says why. The app comes back when the
runtime restarts, until someone stops it.

## Local values

Per-machine values such as database URLs and API keys never go into the
repository. Keep them with:

```sh
redpact env set DATABASE_URL     # reads the value from standard input
redpact env list                 # prints the names only
redpact env unset DATABASE_URL
```

Every test of the repository gets them, `env.set` wins over them, and their
values show as `***` in logs. Agents never set or read them: when a test
fails because a variable is missing, the agent tells you its name and asks
you to run `redpact env set`.

## Reports and delivery

Two more sections shape the review:

- `report` sets the `language` agents write reports in (a BCP 47 tag such
  as `en` or `ko`), the `format` (`html`, the default, `markdown` or `any`)
  and an optional `style` file for HTML reports.
- `delivery.how` says which way the dashboard offers first: `merge` (the
  default) merges locally, `pr` pushes the branch and opens a pull request
  on GitHub with the signed-in `gh` CLI.

Both can also be set for every repository on this machine in
`~/.redpact/config.json` ([`schema/config.schema.json`](../schema/config.schema.json),
`redpact schema config`);
keys in a repository's settings win. Leave `report` out of a shared
repository to let each reader choose.

## Share verdicts with Jira

Nothing Redpact records leaves your machine unless you ask for it. The
`share` key of `~/.redpact/config.json` sends a small card to one address
whenever a worktree's verdict, work report or delivery changes:

```json
{
  "secrets": {"REDPACT_SHARE_KEY": "a long random string"},
  "share": {
    "url": "https://<installation-id>.webtrigger.atlassian.app/public/<token>",
    "key": "REDPACT_SHARE_KEY"
  }
}
```

A card holds the repository folder's name, the branch, its commit subjects,
the verdict and its reasons, the names of the tests the branch broke, the
conflicting paths and the report's summary as plain text. It never holds
logs, code, local values or secrets. With `key`, each card carries
`X-Redpact-Signature: sha256=<HMAC-SHA256 of the body>` so the receiver can
refuse anything else sent to the address. The runtime reads `config.json`
for every card, so turning sharing on or off needs no restart.

[`forge/`](../forge/README.md) is a Jira app that receives these cards: it
shows each branch's verdict on the Jira issues its branch name and commit
subjects mention (`feat/PAY-142-retry`), lists a project's agent work,
makes it searchable with JQL (`redpactVerdict = blocked`) and answers
questions about it through a Rovo agent.

## Agent instructions

Agents learn how to work with Redpact from the redpact skill, and the agents
Redpact starts from their prompts and the same skill. `redpact context`
prints your instructions for the worktree it runs in. To add your own instructions, such as
the language to write in, put Markdown files in:

- `~/.redpact/instructions/` for every repository on your machine;
- `.redpact/instructions/` in a repository, committed, for everyone who
  works in it.

The `.md` files of each folder are read in name order and added after
Redpact's own text, the repository's after yours. They win over Redpact's
text on how to work and write, but never replace its rules on testing and
merging. For agents Redpact starts, the repository's instructions come from
its main worktree, so work under review cannot instruct its reviewer.
