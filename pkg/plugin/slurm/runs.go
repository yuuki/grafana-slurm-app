package slurm

import (
	"context"
	"database/sql"
	"fmt"
)

// Run is a lightweight accounting record. Only the selected job needs its
// compressed node list expanded and its TRES resolved.
type Run struct {
	SubmitTime int64  `json:"submitTime"`
	StartTime  int64  `json:"startTime"`
	EndTime    int64  `json:"endTime"`
	State      string `json:"state"`
	NodeList   string `json:"nodeList"`
	ExitCode   int    `json:"exitCode"`
	FailedNode string `json:"failedNode,omitempty"`
	Related    bool   `json:"related"`

	identity runIdentity
	restart  sql.NullInt64
}

type runIdentity struct {
	user, assoc, array, task, het, offset uint32
}

// A restart counter is local to a submission sequence. Never bridge resets,
// missing records, different array tasks, or a reused ID on name alone.
func follows(next, prev Run) bool {
	if !prev.restart.Valid || !next.restart.Valid || next.restart.Int64 != prev.restart.Int64+1 ||
		next.identity != prev.identity || prev.SubmitTime <= 0 || next.SubmitTime <= prev.SubmitTime ||
		prev.EndTime == 0 || prev.EndTime > next.SubmitTime {
		return false
	}
	switch prev.State {
	case "FAILED", "NODE_FAIL", "TIMEOUT", "PREEMPTED", "OUT_OF_MEMORY", "BOOT_FAIL", "REQUEUED":
		return true
	default:
		return false
	}
}

// Newest first. Unrelated submissions remain individually inspectable.
func markRelated(runs []Run, selected int64) {
	for i := range runs {
		if runs[i].SubmitTime != selected {
			continue
		}
		runs[i].Related = true
		for j := i; j > 0 && follows(runs[j-1], runs[j]); j-- {
			runs[j-1].Related = true
		}
		for j := i; j+1 < len(runs) && follows(runs[j], runs[j+1]); j++ {
			runs[j+1].Related = true
		}
		return
	}
}

func (r *Repository) JobRuns(ctx context.Context, jobID uint32, selected int64) ([]Run, error) {
	failedNode, err := r.failedNodeSelectExpression(ctx)
	if err != nil {
		return nil, err
	}
	// restart_cnt is absent on Slurm 23.11. Older or reduced schemas can
	// still list submissions, but cannot establish retry relationships.
	var fields int
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.COLUMNS
 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME IN
 ('restart_cnt','id_user','id_assoc','id_array_job','id_array_task','het_job_id','het_job_offset')`, r.clusterName+"_job_table").Scan(&fields)
	if err != nil {
		return nil, fmt.Errorf("checking run columns: %w", err)
	}
	identity := "NULL, 0, 0, 0, 0, 0, 0"
	if fields == 7 {
		identity = "j.restart_cnt, j.id_user, j.id_assoc, j.id_array_job, j.id_array_task, j.het_job_id, j.het_job_offset"
	}
	//nolint:gosec // G201: validated cluster table and fixed column expressions only.
	query := fmt.Sprintf(`SELECT j.time_submit, j.time_start, j.time_end, j.state,
 COALESCE(j.nodelist,''), j.exit_code, %s, %s FROM %s j
 WHERE j.id_job = ? ORDER BY j.time_submit DESC`, failedNode, identity, r.jobTable())
	rows, err := r.db.QueryContext(ctx, query, jobID)
	if err != nil {
		return nil, fmt.Errorf("querying job runs: %w", err)
	}
	defer rows.Close()
	runs := []Run{}
	for rows.Next() {
		var run Run
		var state int
		id := &run.identity
		if err := rows.Scan(&run.SubmitTime, &run.StartTime, &run.EndTime, &state, &run.NodeList, &run.ExitCode, &run.FailedNode,
			&run.restart, &id.user, &id.assoc, &id.array, &id.task, &id.het, &id.offset); err != nil {
			return nil, fmt.Errorf("scanning job run: %w", err)
		}
		run.State = JobState[state]
		if run.State == "" {
			run.State = "UNKNOWN"
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	markRelated(runs, selected)
	return runs, nil
}
