package slurm

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const queueColumn = "SELECT COUNT.*information_schema.COLUMNS.*COLUMN_NAME = 'tres_req'"

var queueColumns = []string{"id", "name", "user", "account", "partition", "state", "nodes", "submit", "start", "end", "request", "list"}

func TestQueue(t *testing.T) {
	repo, mock := newMockRepository(t)
	mock.ExpectQuery(queueColumn).WithArgs("testcluster_job_table").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(reTresQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(1001, "gpu"))
	query := regexp.QuoteMeta(`WHERE ((j.time_start > 0 AND j.time_start BETWEEN ? AND ?)
		OR (j.state = 0 AND j.time_start = 0 AND j.time_end = 0 AND j.time_submit <= ?)) AND a.user = ?
		ORDER BY (j.time_start = 0) DESC, CASE WHEN j.time_start = 0 THEN j.time_submit END ASC,
			j.time_start DESC, j.id_job DESC LIMIT ?`)
	mock.ExpectQuery(query).WithArgs(100, 200, 200, "alice", nodeFilterMaxRows+1).
		WillReturnRows(sqlmock.NewRows(queueColumns).
			AddRow(1, "pending", "alice", "ml", "gpu", 0, 0, 10, 0, 0, "1001=8", "").
			AddRow(2, "running", "alice", "ml", "gpu", 1, 1, 20, 120, 0, "gres/gpu=2", ""))
	got, err := repo.Queue(context.Background(), JobFilter{User: "alice"}, 100, 200)
	if err != nil || got.Truncated || got.AsOf <= 0 || len(got.Jobs) != 2 {
		t.Fatalf("Queue() = %+v, %v", got, err)
	}
	if p := got.Jobs[0]; p.State != "PENDING" || p.StartTime != 0 || p.SubmitTime != 10 || p.RequestedGPUs != 8 {
		t.Errorf("pending job = %+v", p)
	}
	if j := got.Jobs[1]; j.StartTime != 120 || j.SubmitTime != 20 || j.RequestedGPUs != 2 {
		t.Errorf("started job = %+v", j)
	}
}

func TestQueueCapBeforeNodeMatchingWithoutRequestedTRES(t *testing.T) {
	repo, mock := newMockRepository(t)
	mock.ExpectQuery(queueColumn).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	rows := sqlmock.NewRows(queueColumns)
	for i := 0; i <= nodeFilterMaxRows; i++ {
		nodes := "cpu001"
		if i == 0 || i == nodeFilterMaxRows {
			nodes = "gpu[001-002]"
		}
		rows.AddRow(i+1, "train", "alice", "ml", "gpu", 1, 2, 20, 120, 0, "", nodes)
	}
	mock.ExpectQuery("j.time_end, '', COALESCE.*j.time_start > 0 AND .*UNIX_TIMESTAMP").
		WithArgs(100, 200, 200, 30, nodeFilterMaxRows+1).WillReturnRows(rows)
	got, err := repo.Queue(context.Background(), JobFilter{NodeNames: []string{"gpu002"}, ElapsedMin: 30}, 100, 200)
	if err != nil || !got.Truncated || len(got.Jobs) != 1 || got.Jobs[0].JobID != 1 {
		t.Fatalf("Queue() = %+v, %v", got, err)
	}
}
