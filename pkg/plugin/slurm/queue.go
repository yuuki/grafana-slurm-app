package slurm

import (
	"context"
	"fmt"
	"time"
)

// QueueJob omits expanded node lists and other large details so that grouping,
// drill-down and pagination can all use the same bounded snapshot.
type QueueJob struct {
	JobID         uint32 `json:"jobId"`
	Name          string `json:"name"`
	User          string `json:"user"`
	Account       string `json:"account"`
	Partition     string `json:"partition"`
	State         string `json:"state"`
	NodeCount     int    `json:"nodeCount"`
	SubmitTime    int64  `json:"submitTime"`
	StartTime     int64  `json:"startTime"`
	EndTime       int64  `json:"endTime"`
	RequestedGPUs int    `json:"requestedGPUs,omitempty"`
	// PendingTasks is absent for started jobs and schemas without array counts.
	PendingTasks uint32 `json:"pendingTasks,omitempty"`
}

type QueueSnapshot struct {
	AsOf      int64      `json:"asOf"`
	Jobs      []QueueJob `json:"jobs"`
	Limit     int        `json:"limit"`
	Truncated bool       `json:"truncated"`
}

// Queue includes starts in the window and jobs still pending at query time
// that were submitted by the window end. A lower bound on submission time
// would drop the oldest pending jobs and bias the wait distribution.
func (r *Repository) Queue(ctx context.Context, filter JobFilter, from, to int64) (QueueSnapshot, error) {
	var hasRequest, hasArrayPending int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN COLUMN_NAME = 'tres_req' THEN 1 END),
		COUNT(CASE WHEN COLUMN_NAME = 'array_task_pending' THEN 1 END)
		FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?`,
		r.clusterName+"_job_table").Scan(&hasRequest, &hasArrayPending)
	if err != nil {
		return QueueSnapshot{}, fmt.Errorf("checking queue columns: %w", err)
	}
	request := "''"
	var ids *gpuTRESIDSet
	if hasRequest > 0 {
		request = "COALESCE(j.tres_req, '')"
		ids = r.ensureGPUTRESIDs(ctx)
	}
	arrayPending := "0"
	if hasArrayPending > 0 {
		arrayPending = "COALESCE(j.array_task_pending, 0)"
	}

	// Match compressed node lists in Go, as in ListJobs. Avoid returning
	// nodelist from the database at all if the filter is inactive.
	nodes := make(map[string]struct{}, len(filter.NodeNames))
	nodeList := "''"
	for _, name := range filter.NodeNames {
		nodes[name] = struct{}{}
		nodeList = "COALESCE(j.nodelist, '')"
	}
	filter.NodeNames = nil
	where, args := appendJobFilterClauses("", nil, filter, "partition")
	// A pending job can name several candidate partitions. Keep exact matches
	// too, including a full list selected from metadata autocomplete.
	if filter.Partition != "" {
		where += " AND (j.partition = ? OR (j.state = 0 AND FIND_IN_SET(?, j.partition) > 0))"
		args = append(args, filter.Partition, filter.Partition)
	}
	// Keep oldest pending jobs first even when a busy period exceeds the cap.
	//nolint:gosec // G201: only validated table names, fixed expressions and parameterized clauses are interpolated.
	query := fmt.Sprintf(`SELECT j.id_job, j.job_name, COALESCE(a.user, ''), COALESCE(a.acct, ''),
		j.partition, j.state, j.nodes_alloc, j.time_submit, j.time_start, j.time_end, %s, %s, %s
		FROM %s j LEFT JOIN %s a ON j.id_assoc = a.id_assoc
		WHERE ((j.time_start > 0 AND j.time_start BETWEEN ? AND ?)
			OR (j.state = 0 AND j.time_start = 0 AND j.time_end = 0 AND j.time_submit <= ?))%s
		ORDER BY (j.time_start = 0) DESC, CASE WHEN j.time_start = 0 THEN j.time_submit END ASC,
			j.time_start DESC, j.id_job DESC LIMIT ?`, request, nodeList, arrayPending, r.jobTable(), r.assocTable(), where)

	snapshot := QueueSnapshot{AsOf: time.Now().Unix(), Jobs: []QueueJob{}, Limit: nodeFilterMaxRows}
	args = append([]any{from, to, to}, args...)
	rows, err := r.db.QueryContext(ctx, query, append(args, snapshot.Limit+1)...)
	if err != nil {
		return QueueSnapshot{}, fmt.Errorf("querying queue: %w", err)
	}
	defer rows.Close()
	for i := 0; rows.Next(); i++ {
		if i == snapshot.Limit {
			snapshot.Truncated = true
			break
		}
		var job QueueJob
		var state int
		var tres, list string
		var arrayTasks uint32
		if err := rows.Scan(&job.JobID, &job.Name, &job.User, &job.Account, &job.Partition, &state,
			&job.NodeCount, &job.SubmitTime, &job.StartTime, &job.EndTime, &tres, &list, &arrayTasks); err != nil {
			return QueueSnapshot{}, fmt.Errorf("scanning queue job: %w", err)
		}
		if len(nodes) > 0 && !matchNodeFilter(nodesFromList(list), nodes, filter.NodeMatchMode) {
			continue
		}
		job.State = JobState[state]
		if job.State == "PENDING" && hasArrayPending > 0 {
			// An ordinary job or a split-out array task has no remaining array count.
			job.PendingTasks = max(1, arrayTasks)
		}
		job.RequestedGPUs = parseTRESGPUs(tres, ids)
		snapshot.Jobs = append(snapshot.Jobs, job)
	}
	return snapshot, rows.Err()
}
