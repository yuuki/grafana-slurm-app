import React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { getJobRuns } from '../../../api/slurmApi';
import { JobRun } from '../../../api/types';
import { navigateToComparePage } from '../../JobSearch/navigation';
import { RunHistory } from './RunHistory';

jest.mock('../../../api/slurmApi', () => ({ getJobRuns: jest.fn() }));
jest.mock('../../JobSearch/navigation', () => ({ navigateToComparePage: jest.fn() }));

const job = { clusterId: 'gpu', jobId: 12, submitTime: 200, gpusTotal: 8 };
const success: JobRun = {
  submitTime: 200, startTime: 210, endTime: 300, nodeList: 'node-b', state: 'COMPLETED', exitCode: 0, related: true,
};
const failed: JobRun = {
  submitTime: 100, startTime: 110, endTime: 190, nodeList: 'node-a', state: 'NODE_FAIL', exitCode: 1, failedNode: 'node-a', related: true,
};

describe('RunHistory', () => {
  it('offers an exact link and compares only the selected runs with the successful baseline', async () => {
    jest.mocked(getJobRuns).mockResolvedValueOnce([success, failed, { ...failed, submitTime: 50, related: false }]);
    render(<RunHistory job={job} />);
    const button = await screen.findByRole('button', { name: 'Compare runs (2)' });
    expect(getJobRuns).toHaveBeenCalledWith('gpu', 12, 200);
    expect(screen.getAllByRole('link')[0]).toHaveAttribute('href', '/a/yuuki-slurm-app/jobs/gpu/12?submitTime=100');
    expect(screen.getAllByText('node-a')).toHaveLength(4);
    const checks = screen.getAllByRole('checkbox');
    expect(checks).toHaveLength(2);
    fireEvent.click(checks[0]);
    expect(button).toBeDisabled();
    fireEvent.click(checks[0]);
    fireEvent.click(button);
    const [params] = jest.mocked(navigateToComparePage).mock.calls[0];
    expect(Object.fromEntries(params)).toMatchObject({
      cluster: 'gpu', mode: 'pick', jobs: '12@200,12@100', baseline: '12@200', metric: 'DCGM_FI_DEV_GPU_UTIL',
      from: new Date(110000).toISOString(), to: new Date(300000).toISOString(),
    });
    expect(params.has('x')).toBe(false); // elapsed is the default
  });

  it('lets users inspect unverified records without treating them as retries', async () => {
    jest.mocked(getJobRuns).mockResolvedValueOnce([success, { ...failed, related: false }]);
    render(<RunHistory job={job} />);
    expect(await screen.findByText('Unverified')).toBeInTheDocument();
    expect(screen.getByRole('link')).toBeInTheDocument();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('keeps a single submission dashboard unchanged', async () => {
    jest.mocked(getJobRuns).mockResolvedValueOnce([success]);
    const { container } = render(<RunHistory job={job} />);
    await waitFor(() => expect(getJobRuns).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});
