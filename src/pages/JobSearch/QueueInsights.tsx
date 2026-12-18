import React, { useEffect, useMemo, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2, TimeRange } from '@grafana/data';
import { Alert, Button, LoadingPlaceholder, RadioButtonGroup, useStyles2 } from '@grafana/ui';
import { getQueue } from '../../api/slurmApi';
import { QueueJob, QueueSnapshot } from '../../api/types';
import { JobTimeline } from './JobTimeline';
import { buildListJobsParams, JOBS_PAGE_SIZE, SearchFilters } from './model';
import { formatDuration, formatTimestamp } from './jobTime';
import { formatWait, GroupBy, groupQueue, summarizeQueue, waitSeconds } from './queue';
import { ResolvedTimelineRange } from './timelineRange';

interface Props {
  request: { filters: SearchFilters; timeRange: ResolvedTimelineRange };
  timeRange: TimeRange;
  onTimeRangeChange: (range: TimeRange) => void;
  onOpenJob: (clusterId: string, jobId: number, submitTime: number) => void;
}

const groupOptions: Array<{ label: string; value: GroupBy }> = [
  { label: 'Partition', value: 'partition' },
  { label: 'Account', value: 'account' },
  { label: 'User', value: 'user' },
  { label: 'Requested GPUs', value: 'requestedGPUs' },
];

function getStyles(theme: GrafanaTheme2) {
  return {
    row: css({ display: 'flex', gap: 12, alignItems: 'center', flexWrap: 'wrap', margin: '12px 0' }),
    stats: css({
      display: 'grid', gap: 8, gridTemplateColumns: 'repeat(auto-fit,minmax(150px,1fr))',
      '> div': { padding: 12, background: theme.colors.background.secondary, borderRadius: theme.shape.radius.default },
      strong: { display: 'block', fontSize: 22 },
    }),
    muted: css({ color: theme.colors.text.secondary, fontSize: 12 }),
    scroll: css({
      overflow: 'auto', maxHeight: 260, marginBottom: 16,
      table: { width: '100%', textAlign: 'left', whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' },
      'td, th': { padding: '6px 12px', borderBottom: `1px solid ${theme.colors.border.weak}` },
      th: { position: 'sticky', top: 0, zIndex: 1, background: theme.colors.background.secondary },
      'tr[aria-selected="true"]': { background: theme.colors.action.selected },
    }),
  };
}

export function QueueInsights({ request, timeRange, onTimeRangeChange, onOpenJob }: Props) {
  const styles = useStyles2(getStyles);
  const [snapshot, setSnapshot] = useState<QueueSnapshot>();
  const [error, setError] = useState<string>();
  const [by, setBy] = useState<GroupBy>('partition');
  const [selected, setSelected] = useState<string>();
  const [page, setPage] = useState(0);

  useEffect(() => {
    let active = true;
    setSnapshot(undefined);
    setError(undefined);
    setSelected(undefined);
    setPage(0);
    getQueue(buildListJobsParams(request.filters, { timeRange: request.timeRange }))
      .then((data) => {
        if (active) {
          setSnapshot(data);
        }
      })
      .catch(() => {
        if (active) {
          setError('Failed to load Queue Insights. Search again to retry.');
        }
      });
    return () => { active = false; };
  }, [request]);

  const groups = useMemo(() => groupQueue(snapshot?.jobs ?? [], by), [snapshot, by]);
  const selectedGroup = groups.find((group) => group.key === selected);
  const jobs = selectedGroup?.jobs ?? snapshot?.jobs;
  const stats = useMemo(() => summarizeQueue(jobs ?? []), [jobs]);
  if (error) {
    return <Alert severity="error" title={error} />;
  }
  if (!snapshot || !jobs) {
    return <LoadingPlaceholder text="Loading Queue Insights..." />;
  }

  const { asOf } = snapshot;
  const hasTaskCounts = !snapshot.jobs.some((job) => job.state === 'PENDING' && job.pendingTasks === undefined);
  const pendingLabel = hasTaskCounts ? 'Pending tasks' : 'Pending rows';
  const oldest = jobs.find((job) => job.state === 'PENDING' && job.submitTime > 0);
  const offset = page * JOBS_PAGE_SIZE;
  const visible = jobs.slice(offset, offset + JOBS_PAGE_SIZE);
  const openJob = (job: QueueJob) => onOpenJob(request.filters.clusterId, job.jobId, job.submitTime);
  const selectGroup = (key?: string) => {
    setSelected(key);
    setPage(0);
  };

  return (
    <section aria-label="Queue Insights">
      {snapshot.truncated && (
        <Alert severity="warning" title="Partial queue statistics">
          Only the first {snapshot.limit} candidates were scanned before node matching, with oldest pending jobs first,
          then the most recent starts. Narrow the search to include all matching jobs.
        </Alert>
      )}
      <div className={styles.row}>
        <span className={styles.muted}>
          Snapshot {formatTimestamp(asOf)} · Pending jobs still waiting at refresh and submitted by the range end.
          Wait statistics include valid submissions for jobs started in range.
          {!hasTaskCounts && ' Array task counts are unavailable, so each pending row counts once.'}
          {by === 'partition' && ' Each candidate partition includes the pending job, which counts only once overall.'}
        </span>
      </div>
      <div className={styles.stats}>
        <div>{pendingLabel}<strong>{stats.pending}</strong></div>
        <div>Oldest pending<strong>{formatWait(oldest && waitSeconds(oldest, asOf))}</strong>
          {oldest && <Button fill="text" size="sm" onClick={() => openJob(oldest)}>#{oldest.jobId}</Button>}
        </div>
        <div>Wait samples<strong>{stats.samples}</strong></div>
        <div>Median wait<strong>{formatWait(stats.median)}</strong></div>
        <div>P95 wait<strong>{formatWait(stats.p95)}</strong></div>
      </div>
      <div className={styles.row}>
        Group by
        <RadioButtonGroup size="sm" options={groupOptions} value={by} onChange={(value) => {
          setBy(value);
          selectGroup();
        }} />
        {selectedGroup && (
          <Button size="sm" variant="secondary" icon="times" onClick={() => selectGroup()}>
            Clear group ({selectedGroup.key || 'Unknown'})
          </Button>
        )}
      </div>
      {groups.length > 0 && (
        <div className={styles.scroll}>
          <table aria-label="Wait by group">
            <thead><tr>
              <th>{groupOptions.find((option) => option.value === by)?.label}</th>
              <th>{pendingLabel}</th><th>Wait samples</th><th>Median wait</th><th>P95 wait</th>
            </tr></thead>
            <tbody>
              {groups.map((group) => (
                <tr key={group.key} aria-selected={group === selectedGroup}>
                  <td>
                    <Button size="sm" fill="text" onClick={() => selectGroup(group.key)}>
                      {group.key || 'Unknown'}
                    </Button>
                  </td>
                  <td>{group.pending}</td><td>{group.samples}</td>
                  <td>{formatWait(group.median)}</td><td>{formatWait(group.p95)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <JobTimeline jobs={visible} queue={{ ...request.timeRange, asOf }} loading={false}
        timeRange={timeRange} onTimeRangeChange={onTimeRangeChange} onOpenJob={openJob} />
      {jobs.length > 0 && (
        <>
          <div className={styles.row}>
            <strong>Queue jobs</strong>
            Rows {offset + 1}–{offset + visible.length} of {jobs.length}
            <Button size="sm" variant="secondary" disabled={!page} onClick={() => setPage(page - 1)}>Previous</Button>
            <Button size="sm" variant="secondary" disabled={offset + visible.length >= jobs.length}
              onClick={() => setPage(page + 1)}>Next</Button>
          </div>
          <div className={styles.scroll}>
            <table aria-label="Queue jobs">
              <thead><tr>
                <th>Job ID</th><th>Name</th><th>State</th><th>User</th><th>Account</th><th>Partition</th>
                <th>Requested GPUs</th><th>Submitted</th><th>Wait</th><th>Start</th><th>Elapsed</th>
                {hasTaskCounts && <th>Pending tasks</th>}
              </tr></thead>
              <tbody>
                {visible.map((job) => (
                  <tr key={`${job.jobId}-${job.submitTime}`}>
                    <td><Button size="sm" fill="text" onClick={() => openJob(job)}>{job.jobId}</Button></td>
                    <td>{job.name}</td><td>{job.state}</td><td>{job.user}</td><td>{job.account}</td><td>{job.partition}</td>
                    <td>{job.requestedGPUs ?? '–'}</td><td>{formatTimestamp(job.submitTime)}</td>
                    <td>{formatWait(waitSeconds(job, asOf))}</td><td>{formatTimestamp(job.startTime)}</td>
                    <td>{job.startTime ? formatDuration((job.endTime || asOf) - job.startTime) : '-'}</td>
                    {hasTaskCounts && <td>{job.pendingTasks ?? '–'}</td>}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </section>
  );
}
