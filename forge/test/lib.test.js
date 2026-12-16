import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  appearance,
  commentText,
  forAgent,
  header,
  headline,
  issueKey,
  issuePrefix,
  issueProperty,
  newer,
  noteworthy,
  parseCard,
  projectPrefix,
  validIssue,
  validProject,
} from '../src/lib.js';
import { sign, verified } from '../src/signature.js';

// card.json is written by Redpact's own tests (TestCardContract), so this
// app reads exactly what the Go side sends.
const golden = readFileSync(new URL('./card.json', import.meta.url), 'utf8');
const card = () => JSON.parse(golden);

test('signatures match Redpact report.Sign', () => {
  // The same vector as TestSign in internal/report.
  assert.equal(sign('{"a":1}', 'key'), 'sha256=88a67f24bbcdaed0e6c997404bb79a743baf44c6bab2f4c27328e3009d22e342');
  assert.ok(verified(golden, sign(golden, 'k'), 'k'));
  assert.ok(!verified(golden, sign(golden, 'k'), 'other'));
  assert.ok(!verified(golden + ' ', sign(golden, 'k'), 'k'));
  assert.ok(!verified(golden, undefined, 'k'));
  assert.ok(!verified(golden, 'sha256=short', 'k'));
  assert.ok(!verified(golden, sign(golden, ''), ''));
});

test('header finds a name in any case', () => {
  assert.equal(header({ 'X-Redpact-Signature': ['s'] }, 'x-redpact-signature'), 's');
  assert.equal(header({ 'x-redpact-signature': ['s'] }, 'x-redpact-signature'), 's');
  assert.equal(header({}, 'x-redpact-signature'), undefined);
  assert.equal(header(undefined, 'x'), undefined);
});

test('parseCard reads the card Redpact sends', () => {
  const { card: c, error } = parseCard(golden);
  assert.equal(error, undefined);
  assert.equal(c.branch, 'feat/PAY-142-retry');
  assert.deepEqual(c.issues, ['PAY-142', 'PAY-7']);
});

test('parseCard refuses what is not a card', () => {
  const bad = (mutate) => {
    const c = card();
    mutate(c);
    return parseCard(JSON.stringify(c)).error;
  };
  assert.match(parseCard('').error, /empty/);
  assert.match(parseCard('{').error, /not JSON/);
  assert.match(parseCard('[]').error, /not an object/);
  assert.match(parseCard('x'.repeat(300 * 1024)).error, /too large/);
  assert.match(bad((c) => (c.schema = 'redpact.card/2')), /schema/);
  assert.match(bad((c) => delete c.checkout), /checkout is missing/);
  assert.match(bad((c) => (c.sentAt = 'yesterday')), /sentAt/);
  assert.match(bad((c) => (c.verdict.state = 'great')), /verdict.state/);
  assert.match(bad((c) => (c.issues = ['issue:PAY-1'])), /issue keys/);
  assert.equal(bad((c) => (c.verdict = null)), undefined);
  assert.equal(bad((c) => delete c.conflicts), undefined);
});

test('storage keys keep an issue apart from its namesakes', () => {
  const c = card();
  assert.equal(issueKey('PAY-142', c), 'issue:PAY-142:payments.c1');
  assert.ok(issueKey('PAY-142', c).startsWith(issuePrefix('PAY-142')));
  assert.ok(!issueKey('PAY-1420', c).startsWith(issuePrefix('PAY-142')));
  assert.ok(issueKey('PAY-1420', c).startsWith(projectPrefix('PAY')));
  assert.ok(!issueKey('PAYX-1', c).startsWith(projectPrefix('PAY')));
  assert.equal(issueKey('PAY-1', { ...c, repo: 'a b/c', checkout: 'x:y' }), 'issue:PAY-1:a_b_c.x_y');
  assert.ok(validIssue('PAY-142') && !validIssue('pay-142') && !validIssue('PAY-0'));
  assert.ok(validProject('PAY') && !validProject('PAY-1') && !validProject(''));
});

test('newer keeps the latest card', () => {
  const old = card();
  const next = { ...card(), sentAt: '2026-12-16T10:00:00Z' };
  assert.ok(newer(next, old));
  assert.ok(!newer(old, next));
  assert.ok(newer(old, undefined));
});

test('headline puts a standing delivery before the verdict', () => {
  const c = card();
  assert.equal(headline(c), 'blocked');
  assert.equal(headline({ ...c, verdict: null }), 'not run');
  assert.equal(headline({ ...c, delivery: { state: 'merged' } }), 'merged');
  assert.equal(headline({ ...c, delivery: { state: 'pr_open' } }), 'pr open');
  assert.equal(headline({ ...c, delivery: { state: 'conflict' } }), 'merge failed');
  assert.equal(appearance('blocked'), 'removed');
  assert.equal(appearance('ready'), 'success');
  assert.equal(appearance('not run'), 'default');
});

test('a comment goes out only when the headline changes', () => {
  const blocked = card();
  const ready = { ...card(), verdict: { state: 'ready', reasons: [] }, newFailures: [] };
  assert.ok(noteworthy(blocked, undefined));
  assert.ok(!noteworthy(blocked, blocked));
  assert.ok(noteworthy(ready, blocked));
  assert.ok(!noteworthy({ ...blocked, verdict: null }, undefined));
  assert.equal(
    commentText(blocked),
    'Redpact: payments feat/PAY-142-retry is blocked.\nWhy: a test fails here and passes on the base branch.\nBroken by this branch: unit.',
  );
  assert.equal(commentText(ready), 'Redpact: payments feat/PAY-142-retry is ready.');
});

test('the issue property follows the newest card', () => {
  const blocked = card();
  const ready = { ...card(), checkout: 'c2', branch: 'feat/PAY-142-again', sentAt: '2026-12-16T10:00:00Z', verdict: { state: 'ready', reasons: [] }, newFailures: [] };
  assert.equal(issueProperty([]), null);
  assert.deepEqual(issueProperty([blocked, ready]), {
    verdict: 'ready',
    newFailures: 0,
    updated: '2026-12-16T10:00:00Z',
    branch: 'feat/PAY-142-again',
    repo: 'payments',
    branches: 2,
  });
  assert.equal(issueProperty([{ ...blocked, delivery: { state: 'pr_open' } }]).verdict, 'pr_open');
});

test('the Rovo answer states the facts', () => {
  const text = forAgent([{ issue: 'PAY-142', card: card() }]);
  assert.match(text, /Issue PAY-142: branch feat\/PAY-142-retry of payments, into main\./);
  assert.match(text, /State: blocked\./);
  assert.match(text, /Tests this branch broke: unit\./);
  assert.match(text, /Adds retry with backoff/);
  assert.match(forAgent([]), /no work/);
});
