import { test, expect } from '../fixtures/auth';

test('opens the failed submission and compares it with its successful retry', async ({ page }) => {
  const path = '/jobs/gpu_cluster/29004';
  const latest = page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/api' + path));
  await page.goto('/a/yuuki-slurm-app' + path);
  const success = await (await latest).json();
  expect(success.nodes).toEqual(['gpu-node011']);
  const history = page.getByRole('region', { name: 'Run history' });
  await expect(history.getByRole('checkbox')).toHaveCount(2);
  await expect(history.getByRole('row').filter({ hasText: 'gpu-node009' })).toContainText('Unverified');
  const previous = page.waitForResponse((r) => new URL(r.url()).pathname.endsWith('/api' + path));
  await history.getByRole('row').filter({ hasText: 'NODE_FAIL' }).getByRole('link').click();
  const failed = await (await previous).json();
  expect(failed.nodes).toEqual(['gpu-node010']);
  expect(failed.endTime).toBeLessThan(success.startTime);
  await expect(history.locator('[aria-current="true"]')).toContainText('NODE_FAIL');

  // Keep the accounting requests real. Supply known samples so a swapped node or
  // a series keyed by numeric job ID alone fails the chart assertions.
  await page.route('**/api/datasources/proxy/uid/*/api/v1/query_range', async (route) => {
    const result = [failed, success].map((run, i) => ({
      metric: { instance: run.nodes[0] },
      values: [[run.startTime, i ? '80' : '20'], [run.endTime - 1, i ? '80' : '20']],
    }));
    await route.fulfill({ json: { status: 'success', data: { resultType: 'matrix', result } } });
  });
  await history.getByRole('button', { name: /Compare runs/ }).click();
  const cells = page.getByRole('group', { name: /^Job 29004 ·/ });
  await expect(cells).toHaveCount(2);
  await expect(cells.filter({ hasText: 'completed' })).toContainText('mean 80');
  await expect(cells.filter({ hasText: 'node_fail' })).toContainText('mean 20');
  const params = new URL(page.url()).searchParams;
  expect(params.get('jobs')).toBe(`29004@${success.submitTime},29004@${failed.submitTime}`);
  expect(params.get('baseline')).toBe(`29004@${success.submitTime}`);
  await page.reload();
  await expect(cells).toHaveCount(2);
  await expect(cells.getByText('baseline', { exact: true })).toHaveCount(1);
});
