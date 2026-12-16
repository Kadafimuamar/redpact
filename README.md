<div align="center">

<img src="web/src/assets/redpact.svg" alt="" width="88" height="88">

# Redpact

**Local test runs and merge reports for coding-agent worktrees.**

[![CI](https://github.com/wo658/redpact/actions/workflows/ci.yml/badge.svg)](https://github.com/wo658/redpact/actions/workflows/ci.yml)
[![Edge build](https://img.shields.io/badge/edge-main-7772D5)](https://github.com/wo658/redpact/releases/tag/edge)
[![Go](https://img.shields.io/github/go-mod/go-version/wo658/redpact)](go.mod)
[![License](https://img.shields.io/github/license/wo658/redpact)](LICENSE)

[Install](#install) · [Kotlin demo](https://github.com/wo658/redpact-demo-kotlin#run-with-redpact) · [Connect a repository](#connect-your-own-repository) · [Contributing](CONTRIBUTING.md)

</div>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/dashboard-dark.gif">
    <img src="docs/images/dashboard-light.gif" alt="Redpact dashboard showing the Git graph, a worktree report, file diffs, test commands and a conversation in the Agent panel" width="880">
  </picture>
</p>
<p align="center"><sub>The dashboard on its built-in sample data.</sub></p>

Redpact runs each agent worktree’s existing test commands against isolated
dependencies. It compares failures with the base branch and records the logs
and verdict in a work report. Review the report on the Git graph, then request
a merge to have a Redpact-managed agent integrate the branch.

## Why Redpact

- **Your tests, as they are.** Redpact runs the commands your project already
  has. A test passes or fails by its exit code; there is no test DSL.
- **Isolated dependencies per worktree.** Each worktree leases its own copy of
  the services its tests name, from container snapshots, so parallel agents do
  not share a database.
- **Failures in context.** Failures are compared with the base branch, so a
  report separates what the branch broke from what was already broken.
- **Evidence, not claims.** Every run keeps its log. Only a full run can make
  a branch `ready`.
- **Local and keyless.** Redpact runs on your machine and only drives the
  `claude` or `codex` CLI you are already signed in to. No API keys, no CI
  service.
- **Evidence where the team plans.** Optionally, the [Jira app](forge/README.md)
  shows each agent branch's verdict on the Jira issues it names. Only a
  small signed card leaves your machine, and only once you turn sharing on.

## How it works

```mermaid
flowchart LR
  A[Agent works<br>in a worktree] --> B[redpact test]
  B --> C[Lease services<br>from snapshots]
  C --> D[Run the project's<br>test commands]
  D --> E[Compare failures<br>with the base branch]
  E --> F[Work report<br>logs + verdict]
  F --> G[You review it<br>on the Git graph]
  G -->|request merge| H[Redpact's merge agent<br>integrates the branch]
```

Asking Redpact to merge is the decision: there is no separate approval step.
Only Redpact writes to Git on the agents’ behalf, and the agents it starts
never get a sandbox bypass flag.

## Install

Redpact runs on macOS and Linux. Start Docker before running tests that use a
container workspace or services.

### Ask your coding agent

Paste this into Claude Code or Codex, opened in the repository you want to
test:

```text
Install Redpact and set it up for this repository.
1. Install it: curl -fsSL https://raw.githubusercontent.com/wo658/redpact/main/install.sh | sh
   Put the folder it reports on PATH if needed and check with `redpact version`.
2. Install the redpact plugin for this repository:
   `claude plugin install redpact --marketplace wo658/redpact --scope project`
   for Claude Code, or
   `codex plugin marketplace add wo658/redpact && codex plugin add redpact@redpact`
   for Codex.
3. Read the plugin's skills/redpact/SKILL.md and references/setup.md and
   follow them. Ask me before applying the settings.
```

The agent proposes the test commands, Redpact runs each one once to check
it, and the agent asks you before Redpact writes `.redpact/settings.json`.

### Install it yourself

```sh
curl -fsSL https://raw.githubusercontent.com/wo658/redpact/main/install.sh | sh
redpact version
redpact open
```

`redpact open` opens the dashboard in your browser.

<details>
<summary>Updates and other ways to install</summary>

The script downloads the newest
[release](https://github.com/wo658/redpact/releases/latest) for your system,
checks it against `checksums.txt` and installs it to `~/.local/bin`. Set
`REDPACT_INSTALL_DIR` to install elsewhere and `REDPACT_VERSION` (for example
`v0.1.0`) to pick a release.

Every change to `main` that adds a feature or fixes a bug is released as the
next version. The dashboard looks for a new release once a day, shows
"Update available" in the sidebar and installs it from Settings → App →
Version. `redpact update` does the same from the terminal, and
`redpact update --check` only says whether there is one. The runtime restarts
on the new release once its runs end.

With Go 1.26.5 or later you can also run
`go install github.com/wo658/redpact/cmd/redpact@latest`. That build has the
CLI but no dashboard.

To build from source with the dashboard, use Git, Go and Node.js 24 with npm:

```sh
git clone https://github.com/wo658/redpact.git
cd redpact
(cd web && npm ci && npm run build)
go install -tags webdist ./cmd/redpact
```

Releases follow SemVer from `v0.1.0`; before 1.0 a minor release may change
commands or settings.

</details>

## Try the Kotlin demo

For a configured example, follow the [Kotlin demo quick start](https://github.com/wo658/redpact-demo-kotlin#run-with-redpact).
It provisions a MySQL service and runs a migration check using the project's Gradle wrapper.

## Connect your own repository

Skip this if your agent already did it. From the checkout you want to test, install the `redpact` plugin for your agent.

```text
/plugin install redpact --marketplace wo658/redpact
```

That line runs inside Claude Code. From a shell:

| Agent | Command |
| --- | --- |
| Claude Code | `claude plugin install redpact --marketplace wo658/redpact --scope project` |
| Codex | `codex plugin marketplace add wo658/redpact && codex plugin add redpact@redpact` |

See [Connect a repository](docs/connect.md) for user-wide installs and other
ways to get the skill. The plugin holds one skill with everything an agent
needs to work with Redpact; the CLI answers with facts only. The skill checks
the CLI's contract number with `redpact context` and says which of the two to
update when they differ.

Start a new agent session in the repository and ask
it to set Redpact up. The agent reads the project and proposes the test
commands, Redpact runs each one once to check it, and the agent shows you the
result and asks before Redpact writes `.redpact/settings.json`.

Commit `.claude/settings.json` (if you installed the plugin for the repository) and the generated settings. From then on agents run `redpact test` in their
worktrees. Open a local report link directly in a browser tab, or run
`redpact open` to open the dashboard. Direct browser access trusts the
local machine, including its other local users.

## Workflow reference

<details>
<summary><strong>Record exploratory HTTP requests</strong></summary>

With the application running, start an exploration from its worktree. Use the
URL the application is listening on. For example:

```sh
redpact explore start "Duplicate waitlist entry"
redpact explore curl -i --json '{"user":"one"}' http://localhost:8080/waitlist
redpact explore curl -i --json '{"user":"one"}' http://localhost:8080/waitlist
redpact explore finish --result pass --note "The second request returned 409."
```

Open the checkout's Tests tab to read the session. Refresh an open tab after
recording. Each worktree can have one active exploration. Finish without a
result to save an observation. Sessions are independent of full runs and
merge verdicts. The curl command accepts one HTTP(S) URL and literal data,
method and header options (`-d`, `--data-raw`, `--json`, `-X`, `-H`, `-i`).
Request and response bodies are stored locally up to 16 KiB each and may
contain sensitive values. Headers and URL query strings are omitted from
stored evidence.

</details>

<details>
<summary><strong>Customize agent instructions</strong></summary>

Agents learn how to work with Redpact from the redpact skill, and the agents
Redpact starts from their prompts and the same skill. To add your own instructions, such as the
language to write in, put Markdown files in:

- `~/.redpact/instructions/` for every repository on your machine;
- `.redpact/instructions/` in a repository, committed, for everyone who
  works in it.

They are added after Redpact's own text, the repository's after yours, and
win over it on how to work and write. They never replace Redpact's rules on
testing and merging.

</details>

## Out of scope

Redpact is not an MCP server, never calls an LLM API with a key of its own,
has no test DSL and is not a CI service.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow and checks.

## License

Apache License 2.0. See [LICENSE](LICENSE).
