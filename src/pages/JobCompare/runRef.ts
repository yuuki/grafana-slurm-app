import { JobRecord } from '../../api/types';
import { formatTimestamp } from '../JobSearch/jobTime';
import { jobKey } from '../JobSearch/model';

// Keep legacy numeric IDs readable, but a shared comparison can pin a specific
// accounting row even if the same job is subsequently requeued.
export function validRef(value: string): boolean {
  const match = /^([0-9]+)(?:@([0-9]+))?$/.exec(value);
  return !!match && Number(match[1]) <= 0xffffffff &&
    (match[2] === undefined || Number.isSafeInteger(Number(match[2])));
}

export function runRef(job: Pick<JobRecord, 'jobId' | 'submitTime'>): string {
  return `${job.jobId}@${job.submitTime}`;
}

export function seriesKey(job: JobRecord): string {
  return jobKey(job.clusterId, runRef(job));
}

export function runLabel(job: JobRecord): string {
  return `${job.jobId} · ${formatTimestamp(job.submitTime)}`;
}
