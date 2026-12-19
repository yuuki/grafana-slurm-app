import React, { useEffect, useState } from 'react';
import { css } from '@emotion/css';
import { GrafanaTheme2 } from '@grafana/data';
import { Button, useStyles2 } from '@grafana/ui';
import { getJobRuns } from '../../../api/slurmApi';
import { JobRecord, JobRun } from '../../../api/types';
import { buildJobRoute } from '../../../constants';
import { buildCompareURLParams, COMPARE_JOB_LIMIT, DEFAULT_VIEW_STATE } from '../../JobCompare/model';
import { runRef } from '../../JobCompare/runRef';
import { effectiveEndTime, formatDuration, formatTimestamp } from '../../JobSearch/jobTime';
import { navigateToComparePage } from '../../JobSearch/navigation';

type CurrentJob = Pick<JobRecord, 'clusterId' | 'jobId' | 'submitTime' | 'gpusTotal'>;

function comparable(run: JobRun) {
  return run.related && run.startTime > 0 && !!run.nodeList && run.nodeList !== 'None assigned';
}

function compare(job: CurrentJob, runs: JobRun[]) {
  const ref = (run: JobRun) => runRef({ jobId: job.jobId, submitTime: run.submitTime });
  const success = runs.find((run) => run.state === 'COMPLETED');
  const params = buildCompareURLParams(
    {
      ...DEFAULT_VIEW_STATE,
      jobSetMode: 'pick',
      pickedJobIds: runs.map(ref),
      baselineJobId: success ? ref(success) : '',
      metric: job.gpusTotal > 0 ? 'DCGM_FI_DEV_GPU_UTIL' : 'node_load1',
    },
    { clusterId: job.clusterId },
    {
      from: new Date(Math.min(...runs.map((r) => r.startTime)) * 1000).toISOString(),
      to: runs.some((r) => !r.endTime) ? 'now' : new Date(Math.max(...runs.map((r) => r.endTime)) * 1000).toISOString(),
    }
  );
  navigateToComparePage(params);
}

function getStyles(theme: GrafanaTheme2) {
  return {
    section: css({ marginBottom: theme.spacing(2) }),
    header: css({ display: 'flex', alignItems: 'center', gap: theme.spacing(2), marginBottom: theme.spacing(1) }),
    scroll: css({ overflow: 'auto', maxHeight: 300 }),
    table: css({
      width: '100%',
      fontSize: theme.typography.bodySmall.fontSize,
      'th, td': { textAlign: 'left', padding: theme.spacing(0.75, 1), borderBottom: `1px solid ${theme.colors.border.weak}` },
      th: { color: theme.colors.text.secondary, whiteSpace: 'nowrap' },
      'tr[aria-current="true"]': { background: theme.colors.action.selected },
      a: { color: theme.colors.text.link },
      'td:nth-child(7)': { overflowWrap: 'anywhere', maxWidth: 260 },
    }),
  };
}

export function RunHistory({ job }: { job: CurrentJob }) {
  const styles = useStyles2(getStyles);
  const { clusterId, jobId, submitTime } = job;
  const [runs, setRuns] = useState<JobRun[]>([]);
  const [selected, setSelected] = useState<number[]>([]);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let cancelled = false;
    getJobRuns(clusterId, jobId, submitTime)
      .then((rows) => {
        if (!cancelled) {
          setRuns(rows);
          const eligible = rows.filter(comparable).map((r) => r.submitTime);
          const initial = eligible.includes(submitTime) ? [submitTime, ...eligible.filter((t) => t !== submitTime)] : eligible;
          setSelected(initial.slice(0, COMPARE_JOB_LIMIT));
        }
      })
      .catch(() => !cancelled && setFailed(true));
    return () => {
      cancelled = true;
    };
  }, [clusterId, jobId, submitTime]);

  if (failed) {
    return <p role="status">Run history unavailable.</p>;
  }
  if (runs.length <= 1) {
    return null;
  }
  const canCompare = runs.filter(comparable).length > 1;
  const chosen = runs.filter((r) => selected.includes(r.submitTime));
  return (
    <section className={styles.section} aria-label="Run history">
      <div className={styles.header}>
        <strong>Run history</strong>
        {canCompare && (
          <Button size="sm" disabled={chosen.length < 2} onClick={() => compare(job, chosen)}>
            Compare runs ({chosen.length})
          </Button>
        )}
        {runs.some((r) => !r.related) && <span>Unverified submissions share this ID but have no confirmed retry link.</span>}
      </div>
      <div className={styles.scroll}>
        <table className={styles.table}>
          <thead>
            <tr>
              {['Compare', 'Submitted', 'State', 'Start', 'End', 'Duration', 'Nodes', 'Exit code', 'Failed node'].map((name) => (
                <th key={name} scope="col">{name}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {runs.map((run) => {
              const time = run.submitTime;
              const current = time === submitTime;
              const checked = selected.includes(time);
              return (
                <tr key={time} aria-current={current}>
                  <td>
                    {canCompare && comparable(run) && (
                      <input
                        type="checkbox"
                        aria-label={`Compare submission ${formatTimestamp(time)}`}
                        checked={checked}
                        disabled={!checked && selected.length >= COMPARE_JOB_LIMIT}
                        onChange={() => setSelected(checked ? selected.filter((t) => t !== time) : [...selected, time])}
                      />
                    )}
                    {!run.related && 'Unverified'}
                  </td>
                  <td>
                    {current ? <strong>{formatTimestamp(time)} (current)</strong> : (
                      <a href={buildJobRoute(clusterId, jobId, time)}>{formatTimestamp(time)}</a>
                    )}
                  </td>
                  <td>{run.state}</td>
                  <td>{formatTimestamp(run.startTime)}</td>
                  <td>{formatTimestamp(run.endTime)}</td>
                  <td>{run.startTime ? formatDuration(effectiveEndTime(run) - run.startTime) : '-'}</td>
                  <td>{run.nodeList || '-'}</td>
                  <td>{run.endTime ? run.exitCode : '-'}</td>
                  <td>{run.failedNode || '-'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
}
