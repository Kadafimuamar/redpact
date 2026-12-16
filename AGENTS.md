# Agent instructions

## Product

Redpact is a local tool for agent worktrees. It leases isolated copies of
dependencies (container snapshots), starts the services and the app a test
names in `uses`, runs the project's own test commands in the worktree, judges
each by its exit code, keeps its log as evidence, compares failures with the
base branch and produces a rule-based verdict. Humans review work reports on the Git graph
and merge the branch from there; a Redpact-spawned merge agent integrates it.

Out of scope: MCP servers, API-key LLM calls (Redpact only runs the user's
logged-in `claude` or `codex` CLI), test DSLs, CI SaaS.

Rules not to undo (change the line here in the same commit if you must):

- A test passes or fails by its exit code alone. Never judge it by parsing its
  log; result files only describe failed cases.
- There is no separate approval step: asking Redpact to merge is the decision.
- Only a full run can make the verdict `ready`.
- Redpact never gives the agents it starts a sandbox bypass flag, and only
  Redpact writes to Git on their behalf.
- A person's local values and tokens never reach agents, the repository or
  logs.
- HTML an agent writes is shown only in a sandboxed iframe under a CSP.
- Keep no design documents or copies of the current spec. Code, `schema/`
  descriptions, tests and the skill in `plugin/` are the
  source of truth; write the why in comments, commit messages and pull
  requests. `schema/` describes only what
  people and agents write; every answer is the Go struct in `internal/api`
  that the CLI prints as it is, and the web's types are generated from it.
- Agents decide how to work; Redpact tells them facts and the few limits
  they must keep. What agents read has three layers, each with one kind of
  text. The skill in `plugin/` holds every instruction: when to load
  Redpact, the workflow, every limit and what each error code means, said
  once. The CLI answers with resources and error codes only, never a next
  step, a rule, a reason or advice; answers people read carry no advice
  either. Role prompts in `internal/report` and `internal/agent` hold only
  what their role adds. `api.Contract` numbers the answers' shape and the
  skill names the one it was written for; change both together when a
  command, field or error code an agent relies on changes.

## Layout

```text
cmd/redpact/   single binary: only builds concrete values and passes them on; no logic, no tests
internal/      one flat folder per package, named for what it is about
e2e/           tests that build the binary and drive it as a subprocess
web/           React + TypeScript UI, embedded with go:embed
plugin/        the entry skill as an Agent Plugins 1.0 plugin, listed by
               .claude-plugin/marketplace.json. The binary embeds it only to
               unpack it into its own cache for the agents it starts; it
               never writes it where people's agents read skills
schema/        JSON Schema of the files people and agents write (settings, config, stack), embedded in the binary
forge/         Redpact for Jira, a Forge app that receives the cards config.json's
               share key sends; its own npm package, tested with `npm test`
```

Packages in `internal/` fall in five tiers. A package imports only its own
tier and the tiers below it:

1. Vocabulary: pure types and rules. `evidence` (runs, checkouts, verdicts,
   agent records, environment and sync rules) and `config` (settings, test
   definitions, the service list). Standard library only, no I/O.
2. Outside world: `docker`, `git`, `proc` (shells and programs) and `store`
   (the data folder).
3. State: `checkout`, what the runtime knows about checkouts and
   repositories now: the registry, the work board, the event bus.
4. Features: what Redpact does. `runner` (running tests, recording runs,
   the base branch, services, workspaces, cleanup), `report` (the work
   report, its delivery and the review agent), `agent` (starting and
   signing in agents), `setup` (connecting a repository, checking the
   machine, updates, local values) and `diagram`. They use the outside
   world's own types. An interface is declared only where a test needs a
   fake, and it names those types, so a `docker`, `git`, `proc` or `store`
   value satisfies it as it is, with no copied struct and no adapter in
   `cmd/redpact` that only copies fields. Every feature takes
   `evidence.Clock` and `evidence.Publisher` rather than declaring its own.
5. Entry points: `api` (HTTP API, event stream, web UI and the runtime
   client) and `cli`. `cli` is a thin client of the runtime API: it parses
   arguments, asks `api` and prints the answer the runtime wrote. Only
   what must work without a runtime or from the agent's own sandbox runs
   in its process: the machine setup commands (`connect`, `doctor`,
   `update`), explore's request, `setup scan` (a setup agent's
   sandbox reaches no runtime; `api.LocalScanner`), `context` (the
   version, contract, report settings and instructions), `schema`
   (the embedded input schemas, which the runtime also serves at
   `/api/v1/schemas`), `serve`, `open`, `version` and the no-runtime test
   path, which `cmd/redpact` wires to `api.LocalTester`.

Rules:

- Start with few, large packages and split one only when a part has
  readers of its own. A new step of a feature goes into that feature's
  package; prefix a name that would clash (`MergeDeps`, `AskDeps`).
- Package names are single nouns so calls read well (`evidence.Decide`).
- Time and random IDs are passed in from the shell, never read inside a
  vocabulary package.
- depguard in `.golangci.yml` lists the tiers below features and enforces
  the imports; `scripts/check.sh` runs it. A package in no list counts as a
  feature. It also keeps `cli` to `api`, `config`, `evidence` and the
  embedded schemas, with `setup` and `proc` only in the files of
  the exceptions above.

## Language

Write code, comments, documentation, commit messages and UI copy in English.
Commit subjects follow Conventional Commits (`feat: …`, `fix(runner): …`):
the release number is read from them. CONTRIBUTING.md lists the types and
what each one releases.
This repository is public open source.

The local `notes/` folder may contain private planning documents. It is
excluded from Git. Never commit it, copy its text into tracked files or link to
it from tracked files.

## Tests

- Write the test first and observe a real assertion failure before implementing.
- Prefer table-driven tests. `domain` packages must be testable without Docker.
- Build the local workspace image once per Docker engine with
  `docker build -t redpact-dev:go1.26.5-node24 .redpact`.
- Run the checks through Redpact, from inside the worktree you are changing,
  and follow the redpact skill. `.redpact/settings.json` declares them: `go vet`,
  golangci-lint (pinned in `tools/go.mod`, settings in `.golangci.yml`, which
  also checks gofmt), `go test` and the web checks: Oxfmt, Oxlint, `tsc` and
  Vitest (`npm run check` in `web/`). Use `redpact test` while you work and
  `redpact test --full` before finishing a change:

```bash
redpact test --full
```

- When the full run passes, submit a work report with
  `redpact result --summary "<what and why>"`. Do not merge the branch
  yourself: a person reviews the report and asks Redpact to merge it.
- When you hand work to a subagent in its own worktree, tell it to do the
  same in that worktree: run the tests through Redpact and submit a work
  report. Do not merge its branch into yours; each branch goes through its
  own report.
- `scripts/check.sh` runs the same checks without Redpact. The pre-commit
  hook in `.githooks/` runs it. Enable it once per clone with
  `git config core.hooksPath .githooks`.
- Ignore an error only on purpose and say so: `_ = f()` for best-effort calls,
  or `//nolint:<linter> // reason` when the linters disagree.

## Style

Use braces for every control-flow body, return early instead of `else` after a
return, keep functions focused and comments short, explaining why rather than
what.
