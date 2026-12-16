# Redpact for Jira

A [Forge](https://developer.atlassian.com/platform/forge/) app that brings
the evidence behind coding-agent work into Jira.

Teams now hand Jira issues to coding agents that work in parallel Git
worktrees. [Redpact](../README.md) runs each worktree's own tests on the
developer's machine, compares failures with the base branch and gives the
branch a verdict: `ready`, `blocked`, `stale` or `unverified`. Until now that
evidence stayed on one laptop, while the people who plan and review the work
live in Jira. This app closes the gap:

- **Issue panel.** Every agent branch that names the issue
  (`feat/PAY-142-retry`, or `PAY-142` in a commit subject) shows its verdict,
  why it is not ready, the tests it broke, conflicts, change size and the
  agent's own report.
- **Project page.** *Agent work (Redpact)* lists every agent branch of the
  project's issues with its state, so a lead sees at a glance what is safe to
  merge.
- **JQL.** The `redpact` issue property is indexed:
  `redpactVerdict = blocked`, `redpactNewFailures > 0`,
  `redpactUpdated >= -1d`. Save them as filters or board quick filters.
- **Comments on change.** When a branch's state changes (blocked → ready,
  ready → merged), the app comments on the issue, so watchers hear about it
  without opening anything.
- **Rovo agent.** *Redpact reviewer* answers "Is the agent work on this issue
  ready to merge?" or "Which issues in PAY have blocked agent work?" from
  the same evidence, through the `get-redpact-work` action.

Nothing about the code leaves the machine: Redpact sends a small signed
card (branch, commit subjects, verdict, failing test names, report summary)
only when the person turns sharing on in `~/.redpact/config.json`. Logs,
code, local values and secrets never leave.

```mermaid
flowchart LR
  A[Agent in a worktree] --> B[redpact test --full]
  B --> C[Verdict + work report]
  C -->|signed card, opt-in| D[Forge web trigger]
  D --> E[(Forge storage)]
  E --> F[Issue panel]
  E --> G[Project page]
  D --> H[Issue comment + JQL property]
  E --> I[Rovo agent]
```

## Install

You need Node.js 22 or later, the Forge CLI and a Jira Cloud site where you
can install apps. The Rovo agent needs a site with Rovo: a Forge
[demo site](https://developer.atlassian.com/platform/forge/provision-a-demo-development-site/)
has it, a free developer site may not.

```sh
npm install -g @forge/cli@latest
forge login
forge site provision      # one demo site per developer, with Rovo, for 90 days
cd forge
npm ci
forge register            # gives the app its own id in manifest.yml
forge deploy
forge install --product jira --demo-site   # or --site <your-site>.atlassian.net
```

Pick a long random key and give it to the app:

```sh
openssl rand -hex 32      # the key
forge variables set --encrypt REDPACT_SHARE_KEY <the key>
forge deploy              # variables take effect on the next deploy
```

Create the address Redpact sends cards to:

```sh
forge webtrigger create   # choose the installation and redpact-cards
```

Then turn sharing on in `~/.redpact/config.json` on each developer's machine
([`schema/config.schema.json`](../schema/config.schema.json)):

```json
{
  "secrets": {"REDPACT_SHARE_KEY": "<the key>"},
  "share": {
    "url": "<the web trigger URL>",
    "key": "REDPACT_SHARE_KEY"
  }
}
```

The runtime reads it for every card; no restart is needed. A card is sent
when a full run finishes, a work report is submitted or a delivery changes,
and only when it says something new.

The address and the key are credentials: keep them out of repositories.
The app refuses any card without a valid signature, and keeps the newest card
when cards arrive out of order.

## Try it without agents

Send the sample card from this folder with the key you set:

```sh
URL='<the web trigger URL>'
KEY='<the key>'
BODY="$(sed "s/2026-12-16T09:00:00Z/$(date -u +%Y-%m-%dT%H:%M:%SZ)/" test/card.json)"
SIG="sha256=$(printf %s "$BODY" | openssl dgst -sha256 -hmac "$KEY" -r | cut -d' ' -f1)"
curl -sS -X POST "$URL" -H 'Content-Type: application/json' \
  -H "X-Redpact-Signature: $SIG" --data-binary "$BODY"
```

It names `PAY-142` and `PAY-7`; create those issues in a `PAY` project first,
or edit `issues` in the card.

## Develop

```sh
npm test                  # the card, signature and wording rules in src/lib.js
forge lint                # needs forge login
forge tunnel              # run the functions locally against your site
```

`test/card.json` is written by Redpact's own Go tests
(`TestCardContract` in `internal/report`), so this app is tested against
exactly what the runtime sends. After a change to the card, run
`REDPACT_UPDATE_CARD=1 go test ./internal/report -run CardContract` at the
repository root and commit both sides.

| File | What it holds |
| --- | --- |
| `manifest.yml` | Web trigger, issue panel, project page, issue property, Rovo agent and action |
| `src/index.js` | The web trigger, the panels' resolver and the Rovo action |
| `src/lib.js` | Pure rules: card checks, storage keys, headline, comment, property, Rovo answer |
| `src/signature.js` | HMAC check, Node only |
| `src/frontend/index.jsx` | UI Kit panels |
| `src/agent/prompt.md` | The Rovo agent's prompt |
