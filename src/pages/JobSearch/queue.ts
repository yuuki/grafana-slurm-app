import { QueueJob } from '../../api/types';
import { formatDuration } from './jobTime';

export type GroupBy = 'partition' | 'account' | 'user' | 'requestedGPUs';

export function waitSeconds(job: QueueJob, asOf: number): number | undefined {
  const end = job.startTime || (job.state === 'PENDING' ? asOf : 0);
  return job.submitTime > 0 && job.submitTime <= end ? end - job.submitTime : undefined;
}

export function formatWait(seconds?: number): string {
  if (seconds === undefined) {
    return '–';
  }
  return seconds < 60 ? `${seconds}s` : formatDuration(seconds);
}

// Only completed waits contribute to percentiles. Keep the entire interval,
// including time before the visible window.
export function summarizeQueue(jobs: QueueJob[]) {
  const waits: number[] = [];
  let pending = 0;
  for (const job of jobs) {
    if (job.state === 'PENDING') {
      pending += job.pendingTasks ?? 1;
    } else if (job.startTime > 0) {
      const wait = waitSeconds(job, 0);
      if (wait !== undefined) {
        waits.push(wait);
      }
    }
  }
  waits.sort((a, b) => a - b);
  const n = waits.length;
  const median = n ? (waits[Math.floor((n - 1) / 2)] + waits[Math.floor(n / 2)]) / 2 : undefined;
  return { pending, samples: n, median, p95: waits[Math.ceil(n * 0.95) - 1] };
}

export function groupQueue(jobs: QueueJob[], by: GroupBy) {
  const groups = new Map<string, QueueJob[]>();
  for (const job of jobs) {
    const value = String(job[by] ?? '');
    // A pending job belongs to every candidate partition, but remains one
    // row in the snapshot used for the overall statistics.
    const keys = by === 'partition' && job.state === 'PENDING' ? new Set(value.split(',')) : [value];
    for (const key of keys) {
      const group = groups.get(key);
      if (group) {
        group.push(job);
      } else {
        groups.set(key, [job]);
      }
    }
  }
  return Array.from(groups, ([key, jobs]) => ({ key, jobs, ...summarizeQueue(jobs) }))
    .sort((a, b) => b.pending - a.pending || b.samples - a.samples || a.key.localeCompare(b.key));
}
