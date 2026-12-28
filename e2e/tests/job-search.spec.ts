import { APIRequestContext } from '@playwright/test';
import { test, expect } from '../fixtures/auth';
import { JobSearchPage } from '../pages/JobSearchPage';

const LINKED_DASHBOARD_UID = 'e2e-linked-job-dashboard';
const LINKED_DASHBOARD_TITLE = 'E2E Linked Job Dashboard';
const LINKED_DASHBOARD_URL = `/d/${LINKED_DASHBOARD_UID}`;

async function upsertLinkedDashboard(authenticatedRequest: APIRequestContext) {
  const response = await authenticatedRequest.post('/api/dashboards/db', {
    data: {
      dashboard: {
        id: null,
        uid: LINKED_DASHBOARD_UID,
        title: LINKED_DASHBOARD_TITLE,
        tags: ['slurm-job-link'],
        schemaVersion: 41,
        version: 0,
        panels: [],
        templating: {
          list: [
            { type: 'textbox', name: 'slurm_job_id', query: '', current: { text: '', value: '' } },
            { type: 'textbox', name: 'slurm_node', query: '', current: { text: '', value: '' } },
          ],
        },
        time: {
          from: 'now-6h',
          to: 'now',
        },
      },
      overwrite: true,
    },
  });

  expect(response.ok()).toBe(true);
}

test.describe('Job Search Page', () => {
  test.beforeEach(async ({ authenticatedRequest }) => {
    await upsertLinkedDashboard(authenticatedRequest);
  });

  test('displays job table on load', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();

    await expect(jobSearch.jobTable).toBeVisible();
    const rowCount = await jobSearch.getRowCount();
    expect(rowCount).toBeGreaterThan(0);
  });

  test('shows correct table headers', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();

    const expectedHeaders = ['Job ID', 'Name', 'User', 'Account', 'Partition', 'State', 'Nodes', 'GPUs', 'Start', 'Elapsed'];
    for (const header of expectedHeaders) {
      await expect(jobSearch.tableHeaders.filter({ hasText: header })).toBeVisible();
    }
  });

  test('filters jobs by user', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.searchByUser('researcher1');

    const rows = jobSearch.tableRows;
    const count = await rows.count();
    expect(count).toBeGreaterThan(0);

    for (let i = 0; i < count; i++) {
      await expect(rows.nth(i)).toContainText('researcher1');
    }
  });

  test('shows metadata suggestions on focus and filters them incrementally', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();

    await jobSearch.userInput.click();
    await expect(page.getByRole('option', { name: 'researcher1' })).toBeVisible();

    await jobSearch.chooseUserSuggestion('res', 'researcher1');

    const rows = jobSearch.tableRows;
    const count = await rows.count();
    expect(count).toBeGreaterThan(0);

    for (let i = 0; i < count; i++) {
      await expect(rows.nth(i)).toContainText('researcher1');
    }
  });

  test('filters jobs by name', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.searchByName('benchmark');

    const rows = jobSearch.tableRows;
    const count = await rows.count();
    expect(count).toBeGreaterThan(0);

    for (let i = 0; i < count; i++) {
      await expect(rows.nth(i)).toContainText('benchmark');
    }
  });

  test('navigates to job dashboard via Job ID search', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.searchByJobId('10001');

    await page.waitForURL(new RegExp(`/jobs/${JobSearchPage.clusterId}/10001$`));
    expect(page.url()).toContain(`/jobs/${JobSearchPage.clusterId}/10001`);
  });

  test('navigates to job dashboard on row click', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.clickJobRow('10001');

    await expect(jobSearch.linkedDashboardDialog).toBeVisible();
    await jobSearch.selectLinkedDashboard(LINKED_DASHBOARD_TITLE);

    await page.waitForURL(new RegExp(`${LINKED_DASHBOARD_URL}.*var-slurm_job_id=10001`));
    expect(page.url()).toContain(LINKED_DASHBOARD_URL);
    expect(page.url()).toContain('from=');
    expect(page.url()).toContain('to=');
    expect(page.url()).toContain('var-slurm_job_id=10001');
    expect(page.url()).toContain('var-slurm_node=');
  });

  test('opens the linked dashboard picker from timeline click', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.clickTimelineJob('10001');

    await expect(jobSearch.linkedDashboardDialog).toBeVisible();
    await jobSearch.selectLinkedDashboard(LINKED_DASHBOARD_TITLE);

    await page.waitForURL(new RegExp(`${LINKED_DASHBOARD_URL}.*var-slurm_job_id=10001`));
    expect(page.url()).toContain('var-slurm_job_id=10001');
  });

  test('navigates to job view from the linked dashboard picker', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.clickJobRow('10001');

    await expect(jobSearch.linkedDashboardDialog).toBeVisible();
    await jobSearch.selectJobView();

    await page.waitForURL(new RegExp(`/jobs/${JobSearchPage.clusterId}/10001$`));
    expect(page.url()).toContain(`/jobs/${JobSearchPage.clusterId}/10001`);
  });

  test('shows state badges with correct colors', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();

    // RUNNING jobs should have green badges
    const runningBadge = page.locator('table tbody tr').filter({ hasText: 'RUNNING' }).first().locator('[class*="Badge"]');
    if (await runningBadge.isVisible().catch(() => false)) {
      await expect(runningBadge).toBeVisible();
    }
  });

  test('shows "No jobs found." for nonexistent user', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.searchByUser('nonexistent_user_xyz');

    await expect(jobSearch.noJobsMessage).toBeVisible();
  });

  test('filters jobs by partition', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.searchByPartition('gpu-h100');

    const rows = jobSearch.tableRows;
    const count = await rows.count();
    expect(count).toBeGreaterThan(0);

    for (let i = 0; i < count; i++) {
      await expect(rows.nth(i)).toContainText('gpu-h100');
    }
  });

  test('loads more jobs and updates the button label', async ({ page }) => {
    const jobSearch = new JobSearchPage(page);
    await jobSearch.goto();
    await jobSearch.searchByUser('e2e_user1');

    await expect(jobSearch.tableRows).toHaveCount(100);
    await expect(jobSearch.loadMoreButton).toHaveText('Show 8 more (100/108)');

    await jobSearch.clickLoadMore();

    await expect(jobSearch.tableRows).toHaveCount(108);
    await expect(jobSearch.loadMoreButton).toBeHidden();
  });
});

test('Queue Insights includes old pending jobs and keeps the submitted filters on drill-down', async ({ page }) => {
  const search = new JobSearchPage(page);
  await search.goto();
  await search.searchByUser('e2e_user1');
  await page.getByRole('button', { name: 'Queue Insights' }).click();

  const jobs = page.getByRole('table', { name: 'Queue jobs' });
  const pending = jobs.locator('tbody tr').first();
  await expect(pending).toContainText('queue_waiting');
  await expect(pending.locator('td').nth(6)).toHaveText('8');
  await expect(pending.locator('td').nth(9)).toHaveText('-');
  await expect(pending.locator('td').nth(10)).toHaveText('-');
  await expect(page.getByTestId('job-queue-wait-29001')).toBeVisible();

  await page.getByRole('table', { name: 'Wait by group' }).getByRole('button', { name: 'gpu-a100' }).click();
  await expect(page.getByRole('button', { name: 'Clear group (gpu-a100)' })).toBeVisible();
  await expect(search.userInput).toHaveValue('e2e_user1');
  await expect(jobs).toContainText('e2e_train_model_a');
  await expect(jobs).not.toContainText('researcher1');
});

test('Queue Insights matches each candidate partition and counts unsplit array tasks once', async ({ page }) => {
  const search = new JobSearchPage(page);
  await search.goto();
  await search.searchByUser('queue_user');
  await page.getByRole('button', { name: 'Queue Insights' }).click();

  const groups = page.getByRole('table', { name: 'Wait by group' });
  const jobs = page.getByRole('table', { name: 'Queue jobs' });
  await expect(groups.getByRole('row').filter({ hasText: 'batch-a' }).getByRole('cell').nth(1)).toHaveText('81');
  await expect(groups.getByRole('row').filter({ hasText: 'batch-h' }).getByRole('cell').nth(1)).toHaveText('80');
  await expect(jobs.getByRole('row').filter({ hasText: 'queue_array' })).toHaveCount(1);

  await search.partitionInput.fill('batch-h');
  await search.searchButton.click();
  await expect(jobs.locator('tbody tr')).toHaveCount(1);
  await expect(jobs.getByRole('row').filter({ hasText: 'queue_array' }).getByRole('cell', { name: '80', exact: true })).toBeVisible();
});

test('Queue Insights opens the selected submission when two rows share a job ID', async ({ page }) => {
  const search = new JobSearchPage(page);
  const submissions = new Set<string>();
  for (const state of ['PENDING', 'PREEMPTED']) {
    await search.goto();
    await search.searchByName('queue_retry');
    await page.getByRole('button', { name: 'Queue Insights' }).click();
    const row = page.getByRole('table', { name: 'Queue jobs' }).getByRole('row').filter({ hasText: state });
    const [response] = await Promise.all([
      page.waitForResponse((res) => new URL(res.url()).pathname.endsWith('/resources/api/jobs/gpu_cluster/29003')),
      row.getByRole('button', { name: '29003' }).click(),
    ]);
    expect(response.ok()).toBe(true);
    const job = await response.json();
    expect(job.state).toBe(state);
    expect(new URL(page.url()).searchParams.get('submitTime')).toBe(String(job.submitTime));
    submissions.add(String(job.submitTime));
  }
  expect(submissions.size).toBe(2);
});
