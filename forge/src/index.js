import api, { route } from '@forge/api';
import { kvs, WhereConditions } from '@forge/kvs';
import Resolver from '@forge/resolver';
import { SIGNATURE_HEADER, verified } from './signature';
import {
  commentAdf,
  forAgent,
  header,
  issueKey,
  issuePrefix,
  issueProperty,
  latestFirst,
  newer,
  noteworthy,
  parseCard,
  projectPrefix,
  validIssue,
  validProject,
} from './lib';

// The most cards one panel or answer reads; a project page shows the
// newest of them.
const MAX_CARDS = 200;

function respond(statusCode, body) {
  return {
    statusCode,
    headers: { 'Content-Type': ['application/json'] },
    body: JSON.stringify(body),
  };
}

// receive is the web trigger a Redpact runtime sends its cards to. Every
// card must carry the signature of REDPACT_SHARE_KEY, which the person
// sets both in Redpact's config.json and with `forge variables set`.
export async function receive(request) {
  if (request.method !== 'POST') {
    return respond(405, { error: 'POST a Redpact card' });
  }
  const key = process.env.REDPACT_SHARE_KEY;
  if (!key) {
    return respond(503, { error: 'REDPACT_SHARE_KEY is not set for this app' });
  }
  const body = request.body ?? '';
  if (!verified(body, header(request.headers, SIGNATURE_HEADER), key)) {
    return respond(401, { error: 'the signature does not match' });
  }
  const { card, error } = parseCard(body);
  if (error) {
    return respond(400, { error });
  }
  const stored = [];
  for (const issue of card.issues) {
    const k = issueKey(issue, card);
    const previous = await kvs.get(k);
    if (!newer(card, previous)) {
      continue;
    }
    await kvs.set(k, card);
    stored.push(issue);
    // The comment and the property are for people and JQL; a card is kept
    // even when the issue is gone or the app may not write to it.
    if (noteworthy(card, previous)) {
      await comment(issue, card);
    }
    await setProperty(issue);
  }
  return respond(200, { issues: stored });
}

async function comment(issue, card) {
  try {
    await api.asApp().requestJira(route`/rest/api/3/issue/${issue}/comment`, {
      method: 'POST',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({ body: commentAdf(card) }),
    });
  } catch (e) {
    console.warn(`no comment on ${issue}: ${e}`);
  }
}

async function setProperty(issue) {
  const property = issueProperty((await cardsOf(issuePrefix(issue))).map((e) => e.card));
  if (!property) {
    return;
  }
  try {
    await api.asApp().requestJira(route`/rest/api/3/issue/${issue}/properties/redpact`, {
      method: 'PUT',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify(property),
    });
  } catch (e) {
    console.warn(`no property on ${issue}: ${e}`);
  }
}

// cardsOf returns the stored cards whose key begins with prefix, newest
// first, each with the issue it is kept for.
async function cardsOf(prefix) {
  const entries = [];
  let cursor;
  do {
    let q = kvs.query().where('key', WhereConditions.beginsWith(prefix)).limit(100);
    if (cursor) {
      q = q.cursor(cursor);
    }
    const page = await q.getMany();
    for (const r of page.results) {
      entries.push({ issue: r.key.split(':')[1], card: r.value });
    }
    cursor = page.nextCursor;
  } while (cursor && entries.length < MAX_CARDS);
  const order = latestFirst(entries.map((e) => e.card));
  return entries.sort((a, b) => order.indexOf(a.card) - order.indexOf(b.card));
}

async function issueWork(issue) {
  return validIssue(issue) ? cardsOf(issuePrefix(issue)) : [];
}

async function projectWork(project) {
  return validProject(project) ? cardsOf(projectPrefix(project)) : [];
}

const definitions = new Resolver();

definitions.define('work', async ({ context }) => {
  const ext = context.extension ?? {};
  if (ext.issue?.key) {
    return { scope: 'issue', key: ext.issue.key, entries: await issueWork(ext.issue.key) };
  }
  if (ext.project?.key) {
    return { scope: 'project', key: ext.project.key, entries: await projectWork(ext.project.key) };
  }
  return { scope: 'none', entries: [] };
});

export const resolver = definitions.getDefinitions();

// rovoWork answers the Rovo agent's get-redpact-work action. Inputs are
// only keys to look up; the agent sees what the panels show and no more.
export async function rovoWork(payload) {
  const issue = payload?.issueKey || payload?.context?.jira?.issueKey;
  if (issue) {
    if (!validIssue(issue)) {
      return `${issue} is not a Jira issue key.`;
    }
    return forAgent(await issueWork(issue));
  }
  const project = payload?.projectKey;
  if (project) {
    if (!validProject(project)) {
      return `${project} is not a Jira project key.`;
    }
    return forAgent(await projectWork(project));
  }
  return 'Give an issue key such as PAY-142 or a project key such as PAY.';
}
