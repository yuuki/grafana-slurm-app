import { QueueJob } from '../../api/types';
import { formatWait, groupQueue, summarizeQueue, waitSeconds } from './queue';

const started: QueueJob = {
  jobId: 1, name: 'train', user: 'alice', account: 'team', partition: 'gpu',
  state: 'RUNNING', submitTime: 32400, startTime: 34200, endTime: 0, nodeCount: 1, requestedGPUs: 8,
};

describe('queue wait statistics', () => {
  it('excludes unfinished, cancelled-before-start and invalid waits while retaining zero waits', () => {
    const pending = { ...started, state: 'PENDING', startTime: 0 };
    const jobs = [
      started, pending, { ...pending, state: 'CANCELLED', endTime: 33000 },
      { ...started, submitTime: 0 }, { ...started, submitTime: 34201 }, { ...started, submitTime: 34200 },
    ];
    expect(summarizeQueue(jobs)).toEqual({ pending: 1, samples: 2, median: 900, p95: 1800 });
    expect(waitSeconds(pending, 36000)).toBe(3600);
    expect(formatWait(0)).toBe('0s');
    expect(summarizeQueue([pending])).toEqual({ pending: 1, samples: 0, median: undefined, p95: undefined });
  });

  it('uses the nearest rank for P95 and groups by the requested GPU count', () => {
    const jobs = Array.from({ length: 100 }, (_, i) => ({ ...started, submitTime: started.startTime - i - 1 }));
    expect(summarizeQueue(jobs)).toMatchObject({ samples: 100, median: 50.5, p95: 95 });
    const groups = groupQueue([...jobs, { ...started, requestedGPUs: undefined }], 'requestedGPUs');
    expect(groups[0]).toMatchObject({ key: '8', samples: 100, p95: 95 });
    expect(groups[1]).toMatchObject({ key: '', samples: 1 });
  });
});
