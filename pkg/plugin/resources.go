package plugin

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/yuuki/grafana-slurm-app/pkg/plugin/settings"
	"github.com/yuuki/grafana-slurm-app/pkg/plugin/slurm"
	"github.com/yuuki/grafana-slurm-app/pkg/plugin/templates"
)

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (a *App) handleListClusters(w http.ResponseWriter, r *http.Request) {
	user := backend.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"clusters": a.catalog.ListClusters(user),
	})
}

func (a *App) handleNodeHealth(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	clusterID := query.Get("clusterId")
	if clusterID == "" {
		writeJSONError(w, http.StatusBadRequest, "clusterId is required")
		return
	}

	fromText := query.Get("from")
	toText := query.Get("to")
	if fromText == "" || toText == "" {
		writeJSONError(w, http.StatusBadRequest, "from and to are required")
		return
	}
	from, err := strconv.ParseInt(fromText, 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "from must be an integer")
		return
	}
	to, err := strconv.ParseInt(toText, 10, 64)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "to must be an integer")
		return
	}
	if from >= to {
		writeJSONError(w, http.StatusBadRequest, "from must be less than to")
		return
	}

	user := backend.UserFromContext(r.Context())
	payload, err := a.catalog.NodeHealth(r.Context(), clusterID, user, from, to)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to get node health")
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (a *App) handleQueue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clusterID := q.Get("clusterId")
	if clusterID == "" {
		writeJSONError(w, http.StatusBadRequest, "clusterId is required")
		return
	}
	from, fromErr := strconv.ParseInt(q.Get("from"), 10, 64)
	to, toErr := strconv.ParseInt(q.Get("to"), 10, 64)
	if fromErr != nil || toErr != nil || from < 0 || from >= to {
		writeJSONError(w, http.StatusBadRequest, "expected a valid queue time range")
		return
	}
	user := backend.UserFromContext(r.Context())
	snapshot, err := a.catalog.Queue(r.Context(), clusterID, user, parseJobFilter(q), from, to)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to get queue")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (a *App) handleListJobs(w http.ResponseWriter, r *http.Request) {
	clusterID := r.URL.Query().Get("clusterId")
	if clusterID == "" {
		writeJSONError(w, http.StatusBadRequest, "clusterId is required")
		return
	}

	user := backend.UserFromContext(r.Context())
	query := r.URL.Query()
	templateOverride := query.Get("template")

	if jobIDStr := query.Get("jobId"); jobIDStr != "" {
		jobID, err := strconv.ParseUint(jobIDStr, 10, 32)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid job ID")
			return
		}
		submitTime, err := parseSubmitTime(query)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		job, err := a.catalog.GetJob(r.Context(), user, clusterID, uint32(jobID), templateOverride, submitTime)
		if err != nil {
			a.writeCatalogError(w, err, "Failed to get job")
			return
		}
		jobs := []JobRecord{}
		if job != nil {
			jobs = append(jobs, *job)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"jobs":       jobs,
			"nextCursor": "",
			"total":      len(jobs),
		})
		return
	}

	opts, err := parseListOptions(query)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := a.catalog.ListJobs(r.Context(), user, ListJobsQuery{
		ClusterID:        clusterID,
		TemplateOverride: templateOverride,
		Options:          opts,
	})
	if err != nil {
		a.writeCatalogError(w, err, "Failed to list jobs")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"jobs":       page.Jobs,
		"nextCursor": nextJobsCursor(opts, page),
		"total":      page.Total,
	})
}

// nextJobsCursor returns the cursor of the page after page, or "" when no
// more jobs follow. The cursor names the last job of page, so the next page
// starts right after it whatever starts or ends in the meantime.
func nextJobsCursor(opts slurm.ListJobsOptions, page JobRecordPage) string {
	if !page.HasMore || len(page.Jobs) == 0 {
		return ""
	}
	last := page.Jobs[len(page.Jobs)-1]
	return encodeJobsCursor(
		slurm.JobKey{StartTime: last.StartTime, JobID: last.JobID},
		min(opts.Offset+len(page.Jobs), maxCursorOffset),
	)
}

func (a *App) handleListJobMetadataOptions(w http.ResponseWriter, r *http.Request) {
	clusterID := r.URL.Query().Get("clusterId")
	if clusterID == "" {
		writeJSONError(w, http.StatusBadRequest, "clusterId is required")
		return
	}

	opts, err := parseMetadataValuesOptions(r.URL.Query())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	user := backend.UserFromContext(r.Context())
	values, err := a.catalog.ListMetadataValues(r.Context(), user, clusterID, opts)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to list job metadata options")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"values": values,
	})
}

// An absent selector keeps ID-only links working. A present but invalid one
// cannot safely be treated as absent, even if another run has the same ID.
func parseSubmitTime(query url.Values) (*int64, error) {
	values, ok := query["submitTime"]
	if !ok {
		return nil, nil
	}
	if len(values) != 1 {
		return nil, errors.New("expected one submitTime")
	}
	submitted, err := strconv.ParseUint(values[0], 10, 63)
	if err != nil {
		return nil, errors.New("invalid submitTime")
	}
	return new(int64(submitted)), nil
}

func (a *App) handleJobRuns(w http.ResponseWriter, r *http.Request) {
	clusterID := r.PathValue("clusterId")
	jobID, err := strconv.ParseUint(r.PathValue("jobId"), 10, 32)
	submitted, timeErr := parseSubmitTime(r.URL.Query())
	if clusterID == "" || err != nil || timeErr != nil || submitted == nil {
		writeJSONError(w, http.StatusBadRequest, "expected cluster, job ID and submitTime")
		return
	}
	runs, err := a.catalog.JobRuns(r.Context(), backend.UserFromContext(r.Context()), clusterID, uint32(jobID), *submitted)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to get job runs")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (a *App) handleGetJob(w http.ResponseWriter, r *http.Request) {
	clusterID := r.PathValue("clusterId")
	if clusterID == "" {
		writeJSONError(w, http.StatusBadRequest, "clusterId is required")
		return
	}

	jobIDStr := r.PathValue("jobId")
	jobID, err := strconv.ParseUint(jobIDStr, 10, 32)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid job ID")
		return
	}

	user := backend.UserFromContext(r.Context())
	query := r.URL.Query()
	submitTime, err := parseSubmitTime(query)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	job, err := a.catalog.GetJob(r.Context(), user, clusterID, uint32(jobID), query.Get("template"), submitTime)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to get job")
		return
	}
	if job == nil {
		writeJSONError(w, http.StatusNotFound, "job not found")
		return
	}

	writeJSON(w, http.StatusOK, job)
}

func (a *App) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"templates": templates.Builtins(),
	})
}

func (a *App) handleExportDashboard(w http.ResponseWriter, r *http.Request) {
	user := backend.UserFromContext(r.Context())
	var req exportDashboardRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1*1024*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid export payload")
		return
	}
	if req.ClusterID == "" || req.JobID == 0 {
		writeJSONError(w, http.StatusBadRequest, "clusterId and jobId are required")
		return
	}

	cluster, err := a.catalog.getCluster(req.ClusterID, user)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to resolve cluster for export")
		return
	}
	job, err := a.catalog.GetJob(r.Context(), user, req.ClusterID, req.JobID, req.Template, req.SubmitTime)
	if err != nil {
		a.writeCatalogError(w, err, "Failed to resolve job for export")
		return
	}
	if job == nil {
		writeJSONError(w, http.StatusNotFound, "job not found")
		return
	}

	writeJSON(w, http.StatusOK, buildDashboardPayload(*job, cluster, req.Panels, req.FolderUID))
}

type autoFilterSeries struct {
	SeriesID   string     `json:"seriesId"`
	MetricKey  string     `json:"metricKey"`
	MetricName string     `json:"metricName"`
	Values     []*float64 `json:"values"`
}

type autoFilterRequest struct {
	ClusterID  string                       `json:"clusterId"`
	JobID      string                       `json:"jobId"`
	Timestamps []int64                      `json:"timestamps"`
	Series     []autoFilterSeries           `json:"series"`
	Params     *settings.MetricSifterParams `json:"params,omitempty"`
}

type autoFilterResponse struct {
	SelectedMetricKeys  []string `json:"selectedMetricKeys"`
	SelectedSeriesIDs   []string `json:"selectedSeriesIds,omitempty"`
	SelectedSeriesCount int      `json:"selectedSeriesCount"`
	TotalSeriesCount    int      `json:"totalSeriesCount"`
	SelectedMetricCount int      `json:"selectedMetricCount"`
	TotalMetricCount    int      `json:"totalMetricCount"`
	SelectedWindow      *struct {
		FromMS int64 `json:"fromMs"`
		ToMS   int64 `json:"toMs"`
	} `json:"selectedWindow,omitempty"`
}

func (a *App) handleAutoFilterMetrics(w http.ResponseWriter, r *http.Request) {
	if a.settings == nil || strings.TrimSpace(a.settings.MetricSifterServiceURL) == "" {
		writeJSONError(w, http.StatusBadRequest, "metricsifter service URL is not configured")
		return
	}

	var req autoFilterRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 20*1024*1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid auto-filter payload")
		return
	}
	if req.ClusterID == "" || req.JobID == "" {
		writeJSONError(w, http.StatusBadRequest, "clusterId and jobId are required")
		return
	}

	user := backend.UserFromContext(r.Context())
	if _, err := a.catalog.getCluster(req.ClusterID, user); err != nil {
		a.writeCatalogError(w, err, "Failed to resolve cluster for auto-filter")
		return
	}

	if req.Params == nil {
		req.Params = a.settings.EffectiveMetricSifterParams()
	} else {
		req.Params = req.Params.Clone()
		req.Params.Defaults()
	}
	if err := req.Params.Validate(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	body, err := json.Marshal(req)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to encode auto-filter payload")
		return
	}

	upstreamReq, err := http.NewRequestWithContext(
		r.Context(),
		http.MethodPost,
		strings.TrimRight(a.settings.MetricSifterServiceURL, "/")+"/v1/filter",
		bytes.NewReader(body),
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to build auto-filter request")
		return
	}
	upstreamReq.Header.Set("Content-Type", "application/json")

	client := a.metricSifterHTTPClient
	if client == nil {
		client = &http.Client{}
	}

	resp, err := client.Do(upstreamReq)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			writeJSONError(w, http.StatusGatewayTimeout, "metricsifter request timed out")
			return
		}
		writeJSONError(w, http.StatusBadGateway, "metricsifter request failed")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		writeJSONError(w, http.StatusBadGateway, "metricsifter returned an error")
		return
	}

	var payload autoFilterResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 5*1024*1024)).Decode(&payload); err != nil {
		writeJSONError(w, http.StatusBadGateway, "invalid metricsifter response")
		return
	}

	writeJSON(w, http.StatusOK, payload)
}

func (a *App) writeCatalogError(w http.ResponseWriter, err error, logMessage string) {
	switch {
	case errors.Is(err, ErrForbidden):
		writeJSONError(w, http.StatusForbidden, "access denied for cluster")
	case errors.Is(err, ErrClusterNotFound):
		writeJSONError(w, http.StatusNotFound, "cluster not found")
	default:
		log.DefaultLogger.Error(logMessage, "error", err)
		writeJSONError(w, http.StatusInternalServerError, "request failed")
	}
}

func parseJobFilter(q url.Values) slurm.JobFilter {
	f := slurm.JobFilter{
		User:      q.Get("user"),
		Account:   q.Get("account"),
		Partition: q.Get("partition"),
		State:     q.Get("state"),
		Name:      q.Get("name"),
	}
	if v := q.Get("nodesMin"); v != "" {
		f.NodesMin = clampNonNegativeInt(v)
	}
	if v := q.Get("nodesMax"); v != "" {
		f.NodesMax = clampNonNegativeInt(v)
	}
	if v := q.Get("elapsedMin"); v != "" {
		f.ElapsedMin = clampNonNegativeInt64(v)
	}
	if v := q.Get("elapsedMax"); v != "" {
		f.ElapsedMax = clampNonNegativeInt64(v)
	}
	if v := q.Get("nodeNames"); v != "" {
		var names []string
		for _, n := range strings.Split(v, ",") {
			n = strings.TrimSpace(n)
			if n != "" {
				names = append(names, n)
			}
		}
		f.NodeNames = names
	}
	if v := q.Get("nodeMatchMode"); v != "" {
		v = strings.ToUpper(v)
		if v == slurm.NodeMatchAND || v == slurm.NodeMatchOR {
			f.NodeMatchMode = v
		}
	}
	return f
}

func parseListOptions(q url.Values) (slurm.ListJobsOptions, error) {
	cursor, err := decodeJobsCursor(q.Get("cursor"))
	if err != nil {
		return slurm.ListJobsOptions{}, err
	}
	opts := slurm.ListJobsOptions{
		JobFilter: parseJobFilter(q),
		After:     cursor.After,
		Offset:    cursor.Offset,
		Limit:     100,
	}

	if v := q.Get("from"); v != "" {
		opts.From = clampNonNegativeInt64(v)
	}
	if v := q.Get("to"); v != "" {
		opts.To = clampNonNegativeInt64(v)
	}
	if v := q.Get("limit"); v != "" {
		limit, _ := strconv.Atoi(v)
		if limit > 0 && limit <= 1000 {
			opts.Limit = limit
		}
	}

	return opts, nil
}

func parseMetadataValuesOptions(q url.Values) (slurm.ListMetadataValuesOptions, error) {
	field := q.Get("field")
	if !isSupportedMetadataField(field) {
		return slurm.ListMetadataValuesOptions{}, fmt.Errorf("field must be one of name, user, account, partition")
	}

	opts := slurm.ListMetadataValuesOptions{
		JobFilter: parseJobFilter(q),
		Field:     field,
		Query:     q.Get("query"),
		Limit:     50,
	}

	if v := q.Get("limit"); v != "" {
		limit, _ := strconv.Atoi(v)
		if limit > 0 && limit <= 100 {
			opts.Limit = limit
		}
	}

	return opts, nil
}

func clampNonNegativeInt(s string) int {
	v, _ := strconv.Atoi(s)
	if v < 0 {
		return 0
	}
	return v
}

func clampNonNegativeInt64(s string) int64 {
	v, _ := strconv.ParseInt(s, 10, 64)
	if v < 0 {
		return 0
	}
	return v
}

func isSupportedMetadataField(field string) bool {
	switch field {
	case "name", "user", "account", "partition":
		return true
	default:
		return false
	}
}

// The /api/jobs cursor is opaque to clients: standard base64 of one of
//
//   - "k1:<time_start>:<id_job>:<offset>": a keyset cursor. time_start and
//     id_job are those of the last job of the previous page (slurm.JobKey);
//     offset counts the jobs returned before the next page.
//   - "<offset>": the offset cursor of earlier versions, a plain non-negative
//     decimal integer. It is still accepted, so a page opened before an
//     upgrade keeps loading; the page after it gets a keyset cursor.
//
// Every number is canonical decimal, so a cursor has a single spelling.
const keysetCursorPrefix = "k1:"

// maxCursorOffset bounds the offset of both cursor forms, so adding a page
// length to it cannot overflow.
const maxCursorOffset = math.MaxInt32

var errInvalidCursor = errors.New("invalid cursor")

// jobsCursor is a decoded /api/jobs cursor. The zero value is the first page.
type jobsCursor struct {
	// After is the last job of the previous page; nil for the first page and
	// for a legacy offset cursor.
	After *slurm.JobKey
	// Offset is the number of jobs before the page (slurm.ListJobsOptions).
	Offset int
}

func encodeJobsCursor(after slurm.JobKey, offset int) string {
	text := keysetCursorPrefix +
		strconv.FormatInt(after.StartTime, 10) + ":" +
		strconv.FormatUint(uint64(after.JobID), 10) + ":" +
		strconv.Itoa(offset)
	return base64.StdEncoding.EncodeToString([]byte(text))
}

// decodeJobsCursor decodes a cursor from encodeJobsCursor or a legacy offset
// cursor. Anything else is errInvalidCursor, which the handler reports as a
// bad request instead of silently restarting at the first page.
func decodeJobsCursor(cursor string) (jobsCursor, error) {
	if cursor == "" {
		return jobsCursor{}, nil
	}
	raw, err := base64.StdEncoding.DecodeString(cursor)
	if err != nil {
		return jobsCursor{}, errInvalidCursor
	}
	text := string(raw)

	if keyset, ok := strings.CutPrefix(text, keysetCursorPrefix); ok {
		fields := strings.Split(keyset, ":")
		if len(fields) != 3 {
			return jobsCursor{}, errInvalidCursor
		}
		startTime, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || strconv.FormatInt(startTime, 10) != fields[0] {
			return jobsCursor{}, errInvalidCursor
		}
		jobID, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil || strconv.FormatUint(jobID, 10) != fields[1] {
			return jobsCursor{}, errInvalidCursor
		}
		offset, err := strconv.ParseInt(fields[2], 10, 32)
		if err != nil || offset < 0 || strconv.FormatInt(offset, 10) != fields[2] {
			return jobsCursor{}, errInvalidCursor
		}
		return jobsCursor{
			After:  &slurm.JobKey{StartTime: startTime, JobID: uint32(jobID)},
			Offset: int(offset),
		}, nil
	}

	// A legacy offset: decimal digits only, so neither a sign nor spaces.
	// A negative offset used to make the node-filter path of ListJobs panic
	// on a negative slice index.
	if strings.TrimLeft(text, "0123456789") != "" {
		return jobsCursor{}, errInvalidCursor
	}
	offset, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return jobsCursor{}, errInvalidCursor
	}
	return jobsCursor{Offset: int(offset)}, nil
}
