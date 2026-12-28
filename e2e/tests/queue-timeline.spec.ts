import { test, expect } from '../fixtures/auth';
import { JobSearchPage } from '../pages/JobSearchPage';

test('short queue bars preserve their wait fraction and remain clickable at the range end', async ({ page }) => {
  // Tie the fixture to the exact second of the request, including the inclusive right boundary.
  await page.route('**/resources/api/jobs/queue?*', async (route) => {
    const to = Number(new URL(route.request().url()).searchParams.get('to'));
    const job = { user: 'alice', account: 'ml', partition: 'gpu', nodeCount: 1 };
    await route.fulfill({
      json: {
        asOf: to,
        truncated: false,
        limit: 10000,
        jobs: [
          { ...job, jobId: 91, name: 'new', state: 'PENDING', submitTime: to, startTime: 0, endTime: 0 },
          { ...job, jobId: 92, name: 'short', state: 'COMPLETED', submitTime: to - 3600, startTime: to - 3570, endTime: to - 3540 },
        ],
      },
    });
  });
  await new JobSearchPage(page).goto();
  await page.getByRole('button', { name: 'Queue Insights' }).click();

  const pending = page.getByTestId('job-timeline-bar-91');
  await pending.click({ trial: true });
  await expect(pending).toBeInViewport({ ratio: 0.99 });
  for (const [id, expected] of [[91, 1], [92, 0.5]]) {
    const bar = await page.getByTestId(`job-timeline-bar-${id}`).boundingBox();
    const wait = await page.getByTestId(`job-queue-wait-${id}`).boundingBox();
    expect(wait!.width / bar!.width).toBeCloseTo(expected);
  }
});
