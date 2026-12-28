# Job Search

The Job Search page is the main entry point for finding and browsing Slurm jobs. It provides filters, an interactive timeline, and a sortable job table.

![Job Search page with filters, timeline, and job table](./images/job-timeline.png)

## Cluster Selection

Select the target Slurm cluster from the **Cluster** dropdown at the top of the page. If your Grafana instance monitors multiple clusters, each cluster has its own jobs and metrics datasource.

## Filters

Use the filter bar to narrow down jobs:

| Filter | Description |
|--------|-------------|
| **Job ID** | Direct lookup by Slurm job ID. Bypasses other filters and jumps straight to the job dashboard. |
| **Job Name** | Search by job name with autocomplete suggestions |
| **User** | Filter by the submitting user (autocomplete) |
| **Account** | Filter by Slurm account (autocomplete) |
| **Partition** | Filter by Slurm partition (autocomplete) |
| **State** | Filter by job state: All, Running, Completed, Failed, Pending, Cancelled, Timeout |
| **Nodes (min / max)** | Filter by allocated node count. Specify a minimum, maximum, or both to define a range. |
| **Elapsed (min / max)** | Filter by wall-clock runtime. Enter hours and minutes (e.g., `1 h 30 m`). For running jobs the elapsed time is calculated up to now. Pending jobs (not yet started) are automatically excluded. |

Click the **Search** button to apply filters. Filter values are saved to your browser's local storage and restored on your next visit.

## Queue Insights

![Queue Insights showing pending array tasks, overlapping partitions and two submissions of the same job](./images/queue-insights.png)

Select **Queue Insights** to see how long jobs wait for resources. The view uses the configured slurmdbd database. Click **Search** to refresh the snapshot with the current filters and time range.

- **Pending tasks** counts tasks still waiting at refresh that were submitted by the end of the selected range. A single array row with 80 unstarted tasks contributes 80 to the count. On schemas without `array_task_pending`, **Pending rows** counts accounting records instead. The oldest submissions appear first, including those submitted before the range began. Their wait is the time since submission, and their start and elapsed fields stay blank. This is a current snapshot even when looking at a past window.
- **Wait samples**, **Median wait** and **P95 wait** cover jobs that started in the selected range. Each sample runs from submission to start, including time before the visible window. Jobs cancelled before starting and missing or inconsistent submission times contribute no sample. P95 uses the nearest rank.
- **Group by** partition, account, user or requested GPUs. Select a group to narrow the cards, timeline and job list using the same snapshot. **Clear group** restores the full selection. Requested GPU counts come from `tres_req`. Jobs without an identifiable positive GPU request appear under **Unknown**.
- **Partition** matches each candidate for a pending job. For example, a job submitted to `a100,h100` appears under both partitions and contributes once to the overall count. The groups can overlap. Started jobs use the partition that ran the job.
- **Queue wait** is striped on the timeline. The solid segment shows execution. Hover over a bar for the full wait. The arrows and zoom use the displayed snapshot as their starting point.
- **Job ID** opens the dashboard for the selected submission. The link includes the submission time so that two attempts with the same job ID open their respective records.

The table and timeline show 100 accounting rows per page. Summary values include all pages. For large searches the view scans up to 10,000 candidate rows before matching compressed node names, prioritizing the oldest pending jobs and then the most recent starts. A warning identifies partial results. Narrow the filters or time range to reduce the candidate count.

## Job Timeline

The timeline visualization shows jobs as horizontal bars on a time axis. Each bar represents a single job, color-coded by state:

- **Green**: Running
- **Blue**: Completed
- **Red**: Failed
- **Orange**: Pending / Suspended / Timeout
- **Gray**: Cancelled / Preempted

The timeline displays job ID, name, partition, user, and node count. Use the time range picker (default: last 24 hours) and the navigation arrows to pan across time.

Click any bar to open the job's dashboard.

## Job Table

Below the timeline, a table lists all matching jobs with the following columns:

| Column | Description |
|--------|-------------|
| Job ID | Slurm job identifier |
| Name | Job name |
| User | Submitting user |
| Account | Slurm account |
| Partition | Slurm partition |
| State | Color-coded state badge |
| Nodes | Number of allocated nodes |
| GPUs | Total GPU count (or `-` if none) |
| Start | Job start timestamp |
| Elapsed | Wall-clock duration |

Click any row to open the [Job Dashboard](./job-dashboard.md) for that job.

### Pagination

The table and the timeline load 100 jobs at a time, newest start time first (jobs that started in the same second are ordered by descending job ID). **Show more** loads the next 100.

- **Show more** continues the search that loaded the first page: the same submitted filters and the same absolute time range. A relative range such as `now-24h` is resolved once, when you search; edits in the filter bar take effect only when you click **Search**.
- Each page starts right after the last job already loaded, so jobs that start or leave the time range in the meantime never repeat or skip a row. A job shown once is never shown twice. Jobs that started after the first page appear on the next search.
- With a **Node Names** filter, each page looks at up to 10,000 jobs after the last loaded one, and the total counts the jobs already loaded plus the matches among those 10,000.

## Linked Dashboard Picker

When clicking a job, a picker may appear if external dashboards tagged with `slurm-job-link` exist in your Grafana instance. This lets you choose between:

- **Job view**: The built-in per-job dashboard
- **External dashboards**: Custom Grafana dashboards that accept Slurm job variables

The picker remembers your last selection per cluster.
