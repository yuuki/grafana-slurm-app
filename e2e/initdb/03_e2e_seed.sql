-- Additional E2E test data (updated for full schema)

INSERT INTO `gpu_cluster_assoc_table`
  (`creation_time`, `id_assoc`, `user`, `acct`, `partition`, `parent_acct`, `id_parent`, `is_def`)
VALUES
  (UNIX_TIMESTAMP()-864000, 100, 'e2e_user1', 'test-team', 'gpu-a100', 'root', 0, 1);

INSERT INTO `gpu_cluster_job_table`
  (`id_job`, `id_assoc`, `id_user`, `id_group`, `job_name`, `partition`,
   `account`, `state`, `nodelist`, `nodes_alloc`, `cpus_req`,
   `time_submit`, `time_eligible`, `time_start`, `time_end`,
   `exit_code`, `priority`, `work_dir`, `tres_alloc`, `tres_req`, `failed_node`)
VALUES
-- Timeout job
(20001, 1, 1001, 100, 'train_timeout_job', 'gpu-a100', 'ml-team', 6,
 'gpu-node[001-002]', 2, 64,
 UNIX_TIMESTAMP()-173100, UNIX_TIMESTAMP()-173000, UNIX_TIMESTAMP()-172800, UNIX_TIMESTAMP()-170000,
 0, 4294000000,
 '/home/researcher1/experiments/timeout',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16', ''),

-- Suspended job
(20002, 2, 1002, 100, 'suspended_analysis', 'gpu-a100', 'ml-team', 2,
 'gpu-node[003-004]', 2, 64,
 UNIX_TIMESTAMP()-3900, UNIX_TIMESTAMP()-3800, UNIX_TIMESTAMP()-3600, 0,
 0, 4294000000,
 '/home/researcher2/experiments/suspended',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:8',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:8', ''),

-- Jobs for e2e_user1 (pagination and filter testing)
(20003, 100, 10100, 100, 'e2e_train_model_a', 'gpu-a100', 'test-team', 3,
 'gpu-node[001-002]', 2, 64,
 UNIX_TIMESTAMP()-50300, UNIX_TIMESTAMP()-50200, UNIX_TIMESTAMP()-50000, UNIX_TIMESTAMP()-48000,
 0, 4294000000,
 '/home/e2e_user1/exp/a',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16', ''),

(20004, 100, 10100, 100, 'e2e_train_model_b', 'gpu-a100', 'test-team', 3,
 'gpu-node[003-004]', 2, 64,
 UNIX_TIMESTAMP()-48300, UNIX_TIMESTAMP()-48200, UNIX_TIMESTAMP()-48000, UNIX_TIMESTAMP()-46000,
 0, 4294000000,
 '/home/e2e_user1/exp/b',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16', ''),

(20005, 100, 10100, 100, 'e2e_train_model_c', 'gpu-a100', 'test-team', 1,
 'gpu-node[005-006]', 2, 64,
 UNIX_TIMESTAMP()-2100, UNIX_TIMESTAMP()-2000, UNIX_TIMESTAMP()-1800, 0,
 0, 4294000000,
 '/home/e2e_user1/exp/c',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16',
 '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16', ''),

-- Deterministic node failure for the Node Health ranking smoke test.
-- Assigned to researcher1 (assoc 1), NOT e2e_user1: the pagination tests
-- assume e2e_user1 has exactly 108 jobs.
(20006, 1, 1001, 100, 'e2e_node_failure', 'gpu-a100', 'ml-team', 7,
 'gpu-node003', 1, 64,
 UNIX_TIMESTAMP()-4300, UNIX_TIMESTAMP()-4200, UNIX_TIMESTAMP()-4000, UNIX_TIMESTAMP()-3900,
 1, 4294000000,
 '/home/researcher1/exp/node-failure',
 '1=64,2=1048576,4=1,5=64,1001=gres/gpu:8',
 '1=64,2=1048576,4=1,5=64,1001=gres/gpu:8', 'gpu-node003');

-- Additional jobs for e2e_user1 to exercise frontend incremental loading
INSERT INTO `gpu_cluster_job_table`
  (`id_job`, `id_assoc`, `id_user`, `id_group`, `job_name`, `partition`,
   `account`, `state`, `nodelist`, `nodes_alloc`, `cpus_req`,
   `time_submit`, `time_eligible`, `time_start`, `time_end`,
   `exit_code`, `priority`, `work_dir`, `tres_alloc`, `tres_req`)
SELECT
  21000 + seq.n,
  100,
  10100,
  100,
  CONCAT('e2e_bulk_job_', seq.n),
  'gpu-a100',
  'test-team',
  IF(MOD(seq.n, 4) = 0, 3, 1),
  'gpu-node[001-002]',
  2,
  64,
  UNIX_TIMESTAMP() - 60000 - (seq.n * 60),
  UNIX_TIMESTAMP() - 59950 - (seq.n * 60),
  UNIX_TIMESTAMP() - 59900 - (seq.n * 60),
  IF(MOD(seq.n, 4) = 0, UNIX_TIMESTAMP() - 59700 - (seq.n * 60), 0),
  0,
  4294000000,
  CONCAT('/home/e2e_user1/bulk/', seq.n),
  '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16',
  '1=64,2=1048576,4=2,5=64,1001=gres/gpu:16'
FROM (
  SELECT ones.n + (tens.n * 10) + (hundreds.n * 100) + 1 AS n
  FROM (
    SELECT 0 AS n UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4
    UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9
  ) ones
  CROSS JOIN (
    SELECT 0 AS n UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4
    UNION ALL SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9
  ) tens
  CROSS JOIN (
    SELECT 0 AS n UNION ALL SELECT 1
  ) hundreds
) seq
WHERE seq.n <= 105;

-- An unstarted job older than the default 24h window should still be visible in Queue Insights.
INSERT INTO gpu_cluster_job_table
  (id_job, id_assoc, job_name, `partition`, state, time_submit, tres_req)
VALUES (29001, 100, 'queue_waiting', 'gpu-a100', 0, UNIX_TIMESTAMP()-172800, 'gres/gpu=8');

-- Keep the pagination fixture's row count stable by using a separate association.
INSERT INTO gpu_cluster_assoc_table
  (creation_time, id_assoc, user, acct, `partition`, parent_acct, id_parent, is_def)
VALUES (UNIX_TIMESTAMP()-864000, 101, 'queue_user', 'test-team', '', 'root', 0, 1);

-- A single pending accounting record can represent many tasks on multiple candidate partitions.
INSERT INTO gpu_cluster_job_table
  (id_job, id_assoc, job_name, `partition`, state, time_submit, id_array_job, array_task_pending)
VALUES (29002, 101, 'queue_array', 'batch-a,batch-h', 0, UNIX_TIMESTAMP()-7200, 29002, 80);

-- The same ID has an earlier execution and a pending resubmission.
INSERT INTO gpu_cluster_job_table
  (id_job, id_assoc, job_name, `partition`, state, time_submit, time_start, time_end, nodelist, nodes_alloc)
VALUES
  (29003, 101, 'queue_retry', 'batch-a', 8, UNIX_TIMESTAMP()-3600, UNIX_TIMESTAMP()-3300, UNIX_TIMESTAMP()-1800, 'gpu-node001', 1),
  (29003, 101, 'queue_retry', 'batch-a', 0, UNIX_TIMESTAMP()-1799, 0, 0, '', 0);

-- An older, unrelated submission followed by a failed run and a successful retry.
INSERT INTO gpu_cluster_assoc_table
  (creation_time, id_assoc, user, acct, `partition`, parent_acct, id_parent, is_def)
VALUES (UNIX_TIMESTAMP()-864000, 102, 'retry_user', 'retry-team', '', 'root', 0, 1);

INSERT INTO gpu_cluster_job_table
  (id_job, id_assoc, id_user, job_name, `partition`, state, time_submit, time_start, time_end,
   nodelist, nodes_alloc, restart_cnt, failed_node, exit_code, tres_alloc)
VALUES
  (29004, 102, 10102, 'old_job', 'gpu-a100', 3, UNIX_TIMESTAMP()-9600, UNIX_TIMESTAMP()-9500, UNIX_TIMESTAMP()-9000,
   'gpu-node009', 1, 0, NULL, 0, 'gres/gpu=8'),
  (29004, 102, 10102, 'retry_job', 'gpu-a100', 7, UNIX_TIMESTAMP()-7200, UNIX_TIMESTAMP()-7100, UNIX_TIMESTAMP()-5400,
   'gpu-node010', 1, 0, 'gpu-node010', 1, 'gres/gpu=8'),
  (29004, 102, 10102, 'retry_job', 'gpu-a100', 3, UNIX_TIMESTAMP()-5399, UNIX_TIMESTAMP()-5300, UNIX_TIMESTAMP()-1800,
   'gpu-node011', 1, 1, NULL, 0, 'gres/gpu=8');
