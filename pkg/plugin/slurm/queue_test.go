package slurm

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const queueColumn = "SELECT COUNT.*COLUMN_NAME = 'tres_req'.*COLUMN_NAME = 'array_task_pending'.*information_schema.COLUMNS"

var queueColumns = []string{"id", "name", "user", "account", "partition", "state", "nodes", "submit", "start", "end", "request", "list", "array_task_pending"}

func expectQueueColumns(mock sqlmock.Sqlmock, tres, array int) {
	mock.ExpectQuery(queueColumn).WithArgs("testcluster_job_table").
		WillReturnRows(sqlmock.NewRows([]string{"tres", "array"}).AddRow(tres, array))
}

func TestQueue(t *testing.T) {
	repo, mock := newMockRepository(t)
	expectQueueColumns(mock, 1, 1)
	mock.ExpectQuery(reTresQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(1001, "gpu"))
	query := regexp.QuoteMeta(`WHERE ((j.time_start > 0 AND j.time_start BETWEEN ? AND ?)
		OR (j.state = 0 AND j.time_start = 0 AND j.time_end = 0 AND j.time_submit <= ?)) AND a.user = ?
		ORDER BY (j.time_start = 0) DESC, CASE WHEN j.time_start = 0 THEN j.time_submit END ASC,
			j.time_start DESC, j.id_job DESC LIMIT ?`)
	mock.ExpectQuery(query).WithArgs(100, 200, 200, "alice", nodeFilterMaxRows+1).
		WillReturnRows(sqlmock.NewRows(queueColumns).
			AddRow(1, "pending", "alice", "ml", "gpu", 0, 0, 10, 0, 0, "1001=8", "", 0).
			AddRow(2, "running", "alice", "ml", "gpu", 1, 1, 20, 120, 0, "gres/gpu=2", "", 0))
	got, err := repo.Queue(context.Background(), JobFilter{User: "alice"}, 100, 200)
	if err != nil || got.Truncated || got.AsOf <= 0 || len(got.Jobs) != 2 {
		t.Fatalf("Queue() = %+v, %v", got, err)
	}
	if p := got.Jobs[0]; p.State != "PENDING" || p.StartTime != 0 || p.SubmitTime != 10 || p.RequestedGPUs != 8 || p.PendingTasks != 1 {
		t.Errorf("pending job = %+v", p)
	}
	if j := got.Jobs[1]; j.StartTime != 120 || j.SubmitTime != 20 || j.RequestedGPUs != 2 || j.PendingTasks != 0 {
		t.Errorf("started job = %+v", j)
	}
}

func TestQueuePendingArrayMatchesCandidatePartition(t *testing.T) {
	repo, mock := newMockRepository(t)
	expectQueueColumns(mock, 0, 1)
	partition := regexp.QuoteMeta("AND a.user = ? AND (j.partition = ? OR (j.state = 0 AND FIND_IN_SET(?, j.partition) > 0)) ORDER BY")
	mock.ExpectQuery("j.time_end, '', '', COALESCE.*array_task_pending.*"+partition).
		WithArgs(100, 200, 200, "alice", "h100", "h100", nodeFilterMaxRows+1).
		WillReturnRows(sqlmock.NewRows(queueColumns).
			AddRow(1, "array", "alice", "ml", "a100,h100", 0, 0, 10, 0, 0, "", "", 80))
	got, err := repo.Queue(context.Background(), JobFilter{User: "alice", Partition: "h100"}, 100, 200)
	if err != nil || len(got.Jobs) != 1 || got.Jobs[0].Partition != "a100,h100" || got.Jobs[0].PendingTasks != 80 {
		t.Fatalf("Queue() = %+v, %v", got, err)
	}
}

func TestQueueWithoutArrayTaskPending(t *testing.T) {
	repo, mock := newMockRepository(t)
	expectQueueColumns(mock, 1, 0)
	mock.ExpectQuery(reTresQuery).WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow(1001, "gpu"))
	mock.ExpectQuery("j.time_end, COALESCE.*tres_req.*, '', 0 FROM").
		WithArgs(100, 200, 200, nodeFilterMaxRows+1).
		WillReturnRows(sqlmock.NewRows(queueColumns).
			AddRow(1, "pending", "alice", "ml", "gpu", 0, 0, 10, 0, 0, "1001=8", "", 0))
	got, err := repo.Queue(context.Background(), JobFilter{}, 100, 200)
	if err != nil || len(got.Jobs) != 1 || got.Jobs[0].PendingTasks != 0 || got.Jobs[0].RequestedGPUs != 8 {
		t.Fatalf("Queue() = %+v, %v", got, err)
	}
}

func TestQueueCapBeforeNodeMatchingWithoutRequestedTRES(t *testing.T) {
	repo, mock := newMockRepository(t)
	expectQueueColumns(mock, 0, 0)
	rows := sqlmock.NewRows(queueColumns)
	for i := 0; i <= nodeFilterMaxRows; i++ {
		nodes := "cpu001"
		if i == 0 || i == nodeFilterMaxRows {
			nodes = "gpu[001-002]"
		}
		rows.AddRow(i+1, "train", "alice", "ml", "gpu", 1, 2, 20, 120, 0, "", nodes, 0)
	}
	mock.ExpectQuery("j.time_end, '', COALESCE.*j.time_start > 0 AND .*UNIX_TIMESTAMP").
		WithArgs(100, 200, 200, 30, nodeFilterMaxRows+1).WillReturnRows(rows)
	got, err := repo.Queue(context.Background(), JobFilter{NodeNames: []string{"gpu002"}, ElapsedMin: 30}, 100, 200)
	if err != nil || !got.Truncated || len(got.Jobs) != 1 || got.Jobs[0].JobID != 1 {
		t.Fatalf("Queue() = %+v, %v", got, err)
	}
}
