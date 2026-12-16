import React, { useEffect, useState } from 'react';
import ForgeReconciler, {
  Box,
  DynamicTable,
  Heading,
  Inline,
  Link,
  Lozenge,
  SectionMessage,
  Spinner,
  Stack,
  Strong,
  Text,
  xcss,
} from '@forge/react';
import { invoke } from '@forge/bridge';
import { appearance, headline, reasons } from '../lib';

const cardBox = xcss({
  borderColor: 'color.border',
  borderStyle: 'solid',
  borderWidth: 'border.width',
  borderRadius: 'border.radius',
  padding: 'space.150',
});

function when(iso) {
  return new Date(iso).toLocaleString();
}

function Verdict({ card }) {
  const word = headline(card);
  return <Lozenge appearance={appearance(word)} isBold>{word}</Lozenge>;
}

// Work is one agent branch on an issue: its verdict, why, the tests it
// broke and what the agent reported.
function Work({ card }) {
  const why = reasons(card);
  return (
    <Box xcss={cardBox}>
      <Stack space="space.100">
        <Inline space="space.100" alignBlock="center" shouldWrap>
          <Verdict card={card} />
          <Text>
            <Strong>{card.branch}</Strong> into {card.base || 'no base'} · {card.repo}
          </Text>
        </Inline>
        <Text>
          {card.files?.changed ?? 0} files, +{card.files?.insertions ?? 0} −{card.files?.deletions ?? 0} · {card.commits.length} commits · report v
          {card.version ?? 0}
          {card.stale ? ' (code changed since)' : ''} · {when(card.sentAt)}
        </Text>
        {why.length > 0 && <Text>Not ready: {why.join('; ')}.</Text>}
        {card.newFailures.length > 0 && (
          <SectionMessage appearance="error" title="Broken by this branch">
            <Text>{card.newFailures.join(', ')}</Text>
          </SectionMessage>
        )}
        {card.conflicts.length > 0 && (
          <SectionMessage appearance="warning" title="Conflicts with the base branch">
            <Text>{card.conflicts.join(', ')}</Text>
          </SectionMessage>
        )}
        {card.delivery?.url && <Link href={card.delivery.url}>Pull request</Link>}
        {card.summary && <Text>{card.summary.length > 600 ? card.summary.slice(0, 600) + '…' : card.summary}</Text>}
      </Stack>
    </Box>
  );
}

function IssuePanel({ entries }) {
  if (entries.length === 0) {
    return <Text>No agent branch names this issue yet. Name the issue key in the branch or a commit subject, and Redpact shares its verdict here.</Text>;
  }
  return (
    <Stack space="space.150">
      {entries.map(({ card }) => (
        <Work key={card.checkout + card.repo} card={card} />
      ))}
    </Stack>
  );
}

function ProjectPage({ project, entries }) {
  const head = {
    cells: [
      { key: 'issue', content: 'Issue' },
      { key: 'state', content: 'State' },
      { key: 'branch', content: 'Branch' },
      { key: 'broken', content: 'Broken tests' },
      { key: 'sent', content: 'Updated' },
    ],
  };
  const rows = entries.map(({ issue, card }) => ({
    key: issue + card.checkout + card.repo,
    cells: [
      { key: 'issue', content: <Link href={`/browse/${issue}`}>{issue}</Link> },
      { key: 'state', content: <Verdict card={card} /> },
      { key: 'branch', content: `${card.repo} · ${card.branch}` },
      { key: 'broken', content: card.newFailures.join(', ') || '—' },
      { key: 'sent', content: when(card.sentAt) },
    ],
  }));
  return (
    <Stack space="space.200">
      <Heading as="h2">Agent work in {project}</Heading>
      <Text>Branches Redpact tested on a developer's machine, by the issue they name. Search them with JQL: redpactVerdict = blocked.</Text>
      <DynamicTable head={head} rows={rows} rowsPerPage={20} emptyView="Redpact has not shared work for this project yet." />
    </Stack>
  );
}

function App() {
  const [work, setWork] = useState(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    invoke('work').then(setWork, () => setFailed(true));
  }, []);
  if (failed) {
    return <SectionMessage appearance="error" title="Redpact work could not be read" />;
  }
  if (!work) {
    return <Spinner label="Loading Redpact work" />;
  }
  if (work.scope === 'project') {
    return <ProjectPage project={work.key} entries={work.entries} />;
  }
  return <IssuePanel entries={work.entries} />;
}

ForgeReconciler.render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
