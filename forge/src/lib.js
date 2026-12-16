// Pure rules of Redpact for Jira: checking and storing the cards a local
// Redpact runtime sends, and what the panels, comments, the issue property
// and the Rovo agent make of them. Nothing here calls Forge, so the tests
// run under plain Node, and the panels import it in the browser.

// CARD_SCHEMA is the card shape this app reads; Redpact's report.CardSchema.
export const CARD_SCHEMA = 'redpact.card/1';

// MAX_BODY keeps one card well under a Forge storage value.
export const MAX_BODY = 200 * 1024;

const ISSUE_KEY = /^[A-Z][A-Z0-9_]+-[1-9][0-9]*$/;
const PROJECT_KEY = /^[A-Z][A-Z0-9_]+$/;

// header returns the first value of a web trigger header, whatever case
// the sender wrote its name in.
export function header(headers, name) {
  for (const [k, v] of Object.entries(headers || {})) {
    if (k.toLowerCase() === name) {
      return Array.isArray(v) ? v[0] : v;
    }
  }
  return undefined;
}

const STATES = ['ready', 'blocked', 'stale', 'unverified'];

// parseCard checks a request body and returns { card } or { error }. Only
// what the panels read is checked; fields a later Redpact adds are kept.
export function parseCard(body) {
  if (typeof body !== 'string' || body.length === 0) {
    return { error: 'empty body' };
  }
  if (body.length > MAX_BODY) {
    return { error: 'card too large' };
  }
  let card;
  try {
    card = JSON.parse(body);
  } catch {
    return { error: 'body is not JSON' };
  }
  if (!card || typeof card !== 'object' || Array.isArray(card)) {
    return { error: 'card is not an object' };
  }
  if (card.schema !== CARD_SCHEMA) {
    return { error: `schema must be ${CARD_SCHEMA}` };
  }
  for (const f of ['checkout', 'repo', 'branch', 'sentAt']) {
    if (typeof card[f] !== 'string' || card[f] === '') {
      return { error: `${f} is missing` };
    }
  }
  if (Number.isNaN(Date.parse(card.sentAt))) {
    return { error: 'sentAt is not a time' };
  }
  if (card.verdict !== null && card.verdict !== undefined && !STATES.includes(card.verdict.state)) {
    return { error: 'verdict.state is unknown' };
  }
  if (!Array.isArray(card.issues) || !card.issues.every((k) => ISSUE_KEY.test(k))) {
    return { error: 'issues must be issue keys' };
  }
  for (const f of ['newFailures', 'conflicts', 'commits']) {
    if (!Array.isArray(card[f])) {
      card[f] = [];
    }
  }
  return { card };
}

// storageId turns a checkout and repository into a storage key part:
// Forge keys allow letters, digits and a few marks only.
export function storageId(card) {
  return `${card.repo}.${card.checkout}`.replace(/[^A-Za-z0-9._-]/g, '_').slice(0, 200);
}

// issueKey is where a card is kept for one issue; issuePrefix finds every
// card of an issue, projectPrefix every card of a project's issues.
export function issueKey(issue, card) {
  return `issue:${issue}:${storageId(card)}`;
}

export function issuePrefix(issue) {
  return `issue:${issue}:`;
}

export function projectPrefix(project) {
  return `issue:${project}-`;
}

export function validIssue(key) {
  return typeof key === 'string' && ISSUE_KEY.test(key);
}

export function validProject(key) {
  return typeof key === 'string' && PROJECT_KEY.test(key);
}

// newer reports whether card should replace stored: cards can arrive out
// of order, and a replayed old one must not undo a newer verdict.
export function newer(card, stored) {
  return !stored || Date.parse(card.sentAt) >= Date.parse(stored.sentAt);
}

// headline is a card's state in one word: the delivery once one stands,
// otherwise the verdict.
export function headline(card) {
  switch (card.delivery?.state) {
    case 'merged':
      return 'merged';
    case 'pr_open':
      return 'pr open';
    case 'queued':
    case 'merging':
      return 'merging';
    case 'conflict':
    case 'failed':
      return 'merge failed';
  }
  return card.verdict?.state ?? 'not run';
}

// appearance is the Lozenge appearance of a headline.
export function appearance(word) {
  switch (word) {
    case 'ready':
    case 'merged':
      return 'success';
    case 'blocked':
    case 'merge failed':
      return 'removed';
    case 'stale':
    case 'merging':
    case 'pr open':
      return 'inprogress';
    default:
      return 'default';
  }
}

const REASONS = {
  new_failures: 'a test fails here and passes on the base branch',
  conflict: 'the branch does not merge cleanly',
  base_moved: 'the base branch moved since the run',
  source_changed: 'the code changed since the run',
  not_run: 'a test did not run to its end',
  not_compared: 'a failure could not be compared with the base branch',
  flaky: 'a test both passed and failed on the same code',
  partial: 'the run left tests out',
};

// reasons explains a verdict in words.
export function reasons(card) {
  return (card.verdict?.reasons ?? []).map((r) => REASONS[r] ?? r);
}

// noteworthy reports whether going from stored to card is worth a comment
// on the issue: the headline changed. A new branch counts once it has a
// verdict.
export function noteworthy(card, stored) {
  const now = headline(card);
  if (now === 'not run') {
    return false;
  }
  return !stored || headline(stored) !== now;
}

// commentText is the comment posted when the headline changes.
export function commentText(card) {
  const word = headline(card);
  const lines = [`Redpact: ${card.repo} ${card.branch} is ${word}.`];
  const why = reasons(card);
  if (word === 'blocked' && why.length > 0) {
    lines.push(`Why: ${why.join('; ')}.`);
  }
  if (card.newFailures.length > 0) {
    lines.push(`Broken by this branch: ${card.newFailures.join(', ')}.`);
  }
  if (card.delivery?.url) {
    lines.push(`Pull request: ${card.delivery.url}`);
  }
  return lines.join('\n');
}

// commentAdf is commentText as an Atlassian Document Format body.
export function commentAdf(card) {
  return {
    version: 1,
    type: 'doc',
    content: commentText(card)
      .split('\n')
      .map((line) => ({ type: 'paragraph', content: [{ type: 'text', text: line }] })),
  };
}

// issueProperty is the redpact issue property: the most recently sent
// card among the issue's, which JQL searches as redpactVerdict,
// redpactNewFailures and redpactUpdated.
export function issueProperty(cards) {
  const latest = latestFirst(cards)[0];
  if (!latest) {
    return null;
  }
  return {
    verdict: headline(latest).replace(' ', '_'),
    newFailures: latest.newFailures.length,
    updated: latest.sentAt,
    branch: latest.branch,
    repo: latest.repo,
    branches: cards.length,
  };
}

// latestFirst sorts cards by when they were sent, newest first.
export function latestFirst(cards) {
  return [...cards].sort((a, b) => Date.parse(b.sentAt) - Date.parse(a.sentAt));
}

// forAgent is what the Rovo action answers: the facts of each card in
// plain words, the summary cut short.
export function forAgent(entries) {
  if (entries.length === 0) {
    return 'Redpact has sent no work for this. Either no agent branch names the issue, or the Redpact runtime does not share its verdicts with this site.';
  }
  return entries
    .map(({ issue, card }) => {
      const lines = [
        `Issue ${issue}: branch ${card.branch} of ${card.repo}, into ${card.base || 'no base branch'}.`,
        `State: ${headline(card)}. Report version ${card.version ?? 0}${card.stale ? ' (the code changed after the report was written)' : ''}.`,
      ];
      const why = reasons(card);
      if (why.length > 0) {
        lines.push(`Not ready because ${why.join('; ')}.`);
      }
      if (card.newFailures.length > 0) {
        lines.push(`Tests this branch broke: ${card.newFailures.join(', ')}.`);
      }
      if (card.conflicts.length > 0) {
        lines.push(`Conflicting files: ${card.conflicts.join(', ')}.`);
      }
      lines.push(`Changes: ${card.files?.changed ?? 0} files, +${card.files?.insertions ?? 0} -${card.files?.deletions ?? 0}, ${card.commits.length} commits.`);
      if (card.summary) {
        lines.push(`Agent's report: ${card.summary.slice(0, 1500)}`);
      }
      lines.push(`Sent ${card.sentAt}.`);
      return lines.join('\n');
    })
    .join('\n\n');
}
