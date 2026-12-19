# Job Dashboard

The Job Dashboard provides a detailed, per-job view of all relevant metrics. It automatically sets the time range to the job's execution window and filters metrics to only the allocated nodes.

![Job Dashboard showing metadata, Metric Explorer, and GPU panels](./images/job-dashboard-top.png)

## Job Metadata

A summary card grid at the top shows key job attributes:

- **Job ID** - Slurm job identifier
- **Name** - Job name
- **User** - Submitting user
- **Partition** - Slurm partition
- **State** - Current state (Running, Completed, Failed, etc.)
- **Nodes** - Number of allocated nodes
- **GPUs** - Total GPU count
- **Pinned** - Number of user-pinned metrics

## Run history

When accounting has several records for the same cluster and job ID, **Run history** lists each submission with its state, start and end times, duration, allocated nodes, exit code and failed node when recorded. Click a submission time to open that run with its own time range and nodes. A link without `submitTime` opens the latest submission. A single record leaves the dashboard unchanged.

Select two or more runs and click **Compare runs** to open [Metric Compare](./metric-compare.md) with their start times aligned. For example, compare GPU utilization before a node failure with the successful retry on a replacement node. Only runs that started and have allocated nodes are eligible. Up to 48 can be selected.

### How retries are identified

The plugin checks the cluster's accounting schema. The Slurm job table includes `restart_cnt` in [24.11](https://github.com/SchedMD/slurm/blob/slurm-24-11-0-1/src/plugins/accounting_storage/mysql/accounting_storage_mysql.c) and [25.11](https://github.com/SchedMD/slurm/blob/slurm-25-11-0-1/src/plugins/accounting_storage/mysql/accounting_storage_mysql.c). The [23.11 schema](https://github.com/SchedMD/slurm/blob/slurm-23-11-0-1/src/plugins/accounting_storage/mysql/accounting_storage_mysql.c) lacks it.

Starting from the displayed record, the plugin follows consecutive restart counts for the same user, association, array task and heterogeneous job component. The earlier attempt must have failed, been preempted or been requeued and ended by the next submission. Gaps, counter resets and missing metadata stop the chain. **Unverified** records can be opened individually and are excluded from **Compare runs**.

## Metric Panels

Below the metadata, metric panels display time-series graphs for the job's allocated nodes. Panels are organized into categories:

### GPU Metrics (DCGM Exporter)

| Panel | Description |
|-------|-------------|
| GPU Utilization | GPU core utilization percentage per node |
| GPU Memory Used | Framebuffer memory usage per GPU |
| GPU Temperature | Temperature with threshold coloring (75C orange, 85C red) |
| GPU Power Usage | Power draw in watts per GPU |
| SM Clock | Streaming multiprocessor clock frequency |
| NVLink Bandwidth | Inter-GPU communication throughput |

### CPU & Memory Metrics (node_exporter)

| Panel | Description |
|-------|-------------|
| CPU Utilization | CPU usage percentage derived from `node_cpu_seconds_total` |
| Memory Usage | Total memory consumption in bytes |

### Network Metrics

| Panel | Description |
|-------|-------------|
| Network Receive | Incoming network throughput (bytes/sec) |
| Network Transmit | Outgoing network throughput (bytes/sec) |

### Disk Metrics

| Panel | Description |
|-------|-------------|
| Disk Read | Read throughput (bytes/sec) |
| Disk Write | Write throughput (bytes/sec) |

## Metric Filtering

Use the filter tabs to focus on specific metric-name prefixes:

- **All** - Show all discovered metric panels
- **Prefix filters** - Show only metrics with a given prefix such as `DCGM_` or `node_`

## Dashboard Templates

The plugin automatically selects a dashboard template based on the job's characteristics:

| Template | Auto-selection Criteria |
|----------|------------------------|
| **Distributed Training** | GPU count >= 8, or GPU partition with name containing `train`, `pretrain`, `finetune`, `sft`, `rlhf` |
| **Inference** | Job name containing `infer`, `serve`, `benchmark`, `eval` |
| **Overview** | Default fallback for all other jobs |

You can override the template by appending `?template=<id>` to the URL.

## Explore in Grafana

Each panel includes an "Explore" icon button that opens the underlying PromQL query in Grafana Explore for deeper investigation.
