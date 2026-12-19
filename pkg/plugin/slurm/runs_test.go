package slurm

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestJobRuns(t *testing.T) {
	for _, tc := range []struct {
		name          string
		fields        int
		expression    string
		first, second any
		linked        bool
	}{
		{"with restart counter", 7, "j.restart_cnt, j.id_user", 0, 1, true},
		{"legacy schema", 6, "NULL, 0, 0, 0, 0, 0, 0", nil, nil, false},
		{"unknown counter", 7, "j.restart_cnt, j.id_user", nil, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, mock := newMockRepository(t)
			mock.ExpectQuery("SELECT COUNT.*FROM information_schema.COLUMNS.*restart_cnt").WithArgs("testcluster_job_table").
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tc.fields))
			rows := sqlmock.NewRows([]string{"submit", "start", "end", "state", "nodes", "exit", "failed", "restart", "user", "assoc", "array", "task", "het", "offset"}).
				AddRow(200, 205, 240, 3, "b", 0, "", tc.second, 1, 2, 0, 4294967294, 0, 0).
				AddRow(100, 110, 199, 7, "a", 1, "a", tc.first, 1, 2, 0, 4294967294, 0, 0)
			mock.ExpectQuery("SELECT .*" + tc.expression + ".*FROM .testcluster_job_table. j WHERE j.id_job = . ORDER BY j.time_submit DESC").
				WithArgs(42).WillReturnRows(rows)
			got, err := repo.JobRuns(context.Background(), 42, 100)
			if err != nil || len(got) != 2 || got[0].Related != tc.linked || !got[1].Related || got[1].FailedNode != "a" ||
				got[1].State != "NODE_FAIL" || got[0].NodeList != "b" || got[0].StartTime != 205 || got[1].ExitCode != 1 {
				t.Fatalf("JobRuns() = %+v, %v", got, err)
			}
		})
	}
}

func TestRunLineage(t *testing.T) {
	run := func(submitted, counter int64) Run {
		return Run{State: "REQUEUED", SubmitTime: submitted, EndTime: submitted + 90, restart: sql.NullInt64{Valid: true, Int64: counter}}
	}
	runs := []Run{run(400, 0), run(300, 2), run(200, 1), run(100, 0)}
	markRelated(runs, 200)
	if runs[0].Related || !runs[1].Related || !runs[2].Related || !runs[3].Related {
		t.Fatalf("unexpected chain around middle run: %+v", runs)
	}
	for name, change := range map[string]func(*Run){
		"owner":             func(r *Run) { r.identity.user++ },
		"association":       func(r *Run) { r.identity.assoc++ },
		"array":             func(r *Run) { r.identity.array++ },
		"sibling task":      func(r *Run) { r.identity.task++ },
		"heterogeneous job": func(r *Run) { r.identity.het++ },
		"component":         func(r *Run) { r.identity.offset++ },
		"counter gap":       func(r *Run) { r.restart.Int64 = 3 },
		"overlap":           func(r *Run) { r.SubmitTime = 180 },
	} {
		t.Run(name, func(t *testing.T) {
			next := run(200, 1)
			change(&next)
			if follows(next, run(100, 0)) {
				t.Error("linked unrelated records")
			}
		})
	}
	prev := run(100, 0)
	prev.State = "COMPLETED"
	if follows(run(200, 1), prev) {
		t.Error("linked a successful submission to another job")
	}
}
