const mockBackendGet = jest.fn();
const mockBackendPost = jest.fn();

jest.mock('@grafana/runtime', () => ({
  getBackendSrv: () => ({
    get: mockBackendGet,
    post: mockBackendPost,
  }),
}));

import { buildJobRoute } from '../constants';
import { getJob, getQueue, listGrafanaOrgUsers, listLinkableDashboards } from './slurmApi';

describe('slurmApi', () => {
  beforeEach(() => {
    mockBackendGet.mockReset();
    mockBackendPost.mockReset();
  });

  it('preserves ID-only links and forwards an explicit submission even when the timestamp is zero', async () => {
    expect(buildJobRoute('gpu', 42)).toBe('/a/yuuki-slurm-app/jobs/gpu/42');
    expect(buildJobRoute('gpu', 42, 100)).toBe('/a/yuuki-slurm-app/jobs/gpu/42?submitTime=100');
    const resource = '/api/plugins/yuuki-slurm-app/resources/api/jobs/gpu/42';
    await getJob('gpu', 42);
    expect(mockBackendGet).toHaveBeenLastCalledWith(resource);
    await getJob('gpu', 42, 'overview', 0);
    expect(mockBackendGet).toHaveBeenLastCalledWith(resource + '?template=overview&submitTime=0');
  });

  it('requests the queue for the full filtered window without jobs pagination', async () => {
    await getQueue({ clusterId: 'abc', from: 100, to: 200, account: 'ml team', limit: 100, cursor: 'page2' });
    expect(mockBackendGet).toHaveBeenCalledWith(
      '/api/plugins/yuuki-slurm-app/resources/api/jobs/queue?clusterId=abc&from=100&to=200&account=ml+team'
    );
  });

  it('requests tagged Grafana dashboards and normalizes the response', async () => {
    mockBackendGet.mockResolvedValue([
      {
        uid: 'linked-job-dashboard',
        title: 'Linked Job Dashboard',
        url: '/d/linked-job-dashboard/job-detail',
        tags: ['slurm-job-link', 'slurm'],
      },
      {
        uid: 'missing-tags',
        title: 'Missing Tags',
        url: '/d/missing-tags/job-detail',
      },
    ]);

    const dashboards = await listLinkableDashboards('slurm-job-link');

    expect(mockBackendGet).toHaveBeenCalledWith('/api/search?type=dash-db&tag=slurm-job-link');
    expect(dashboards).toEqual([
      {
        uid: 'linked-job-dashboard',
        title: 'Linked Job Dashboard',
        url: '/d/linked-job-dashboard/job-detail',
        tags: ['slurm-job-link', 'slurm'],
      },
      {
        uid: 'missing-tags',
        title: 'Missing Tags',
        url: '/d/missing-tags/job-detail',
        tags: [],
      },
    ]);
  });

  it('loads Grafana org users and normalizes unique logins', async () => {
    mockBackendGet.mockResolvedValue([
      { login: 'bob', name: 'Bob Smith' },
      { login: 'alice', email: 'alice@example.com' },
      { login: 'bob', email: 'duplicate@example.com' },
      { name: 'missing-login' },
    ]);

    const users = await listGrafanaOrgUsers();

    expect(mockBackendGet).toHaveBeenCalledWith('/api/org/users');
    expect(users).toEqual([
      { login: 'alice', displayLabel: 'alice' },
      { login: 'bob', displayLabel: 'bob' },
    ]);
  });
});
