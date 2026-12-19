package plugin

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/yuuki/grafana-slurm-app/pkg/plugin/settings"
	"github.com/yuuki/grafana-slurm-app/pkg/plugin/slurm"
	"github.com/yuuki/grafana-slurm-app/pkg/plugin/templates"
)

var (
	ErrForbidden       = errors.New("forbidden")
	ErrClusterNotFound = errors.New("cluster not found")
)

type JobRepository interface {
	JobRuns(ctx context.Context, jobID uint32, selected int64) ([]slurm.Run, error)
	Queue(ctx context.Context, filter slurm.JobFilter, from, to int64) (slurm.QueueSnapshot, error)
	ListJobs(ctx context.Context, opts slurm.ListJobsOptions) (slurm.JobPage, error)
	ListMetadataValues(ctx context.Context, opts slurm.ListMetadataValuesOptions) ([]string, error)
	ListNodeStatsJobs(ctx context.Context, from, to, limit int64) ([]slurm.NodeStatsJob, bool, error)
	GetJob(ctx context.Context, jobID uint32, submitTime *int64) (*slurm.Job, error)
}

type RepositoryProvider func(cluster settings.ClusterProfile) (JobRepository, error)

type ClusterSummary struct {
	ID                    string                   `json:"id"`
	DisplayName           string                   `json:"displayName"`
	SlurmClusterName      string                   `json:"slurmClusterName"`
	MetricsDatasourceUID  string                   `json:"metricsDatasourceUid"`
	MetricsType           settings.MetricsType     `json:"metricsType"`
	AggregationNodeLabels []string                 `json:"aggregationNodeLabels"`
	InstanceLabel         string                   `json:"instanceLabel"`
	NodeMatcherMode       settings.NodeMatcherMode `json:"nodeMatcherMode"`
	DefaultTemplateID     string                   `json:"defaultTemplateId"`
	MetricsFilterLabel    string                   `json:"metricsFilterLabel"`
	MetricsFilterValue    string                   `json:"metricsFilterValue"`
	CPUUtilizationExpr    string                   `json:"cpuUtilizationExpr,omitempty"`
	GPUUtilizationExpr    string                   `json:"gpuUtilizationExpr,omitempty"`
}

type ClusterRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type NodeHealthWindow struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type NodeHealthPayload struct {
	Cluster   ClusterRef         `json:"cluster"`
	Window    NodeHealthWindow   `json:"window"`
	Baseline  NodeHealthBaseline `json:"baseline"`
	Truncated bool               `json:"truncated"`
	Nodes     []NodeHealthStats  `json:"nodes"`
}

const nodeHealthJobLimit int64 = 20000

type JobRecord struct {
	ClusterID  string   `json:"clusterId"`
	JobID      uint32   `json:"jobId"`
	Name       string   `json:"name"`
	User       string   `json:"user"`
	Account    string   `json:"account"`
	Partition  string   `json:"partition"`
	State      string   `json:"state"`
	Nodes      []string `json:"nodes"`
	NodeList   string   `json:"nodeList"`
	NodeCount  int      `json:"nodeCount"`
	GPUsTotal  int      `json:"gpusTotal"`
	SubmitTime int64    `json:"submitTime"`
	StartTime  int64    `json:"startTime"`
	EndTime    int64    `json:"endTime"`
	ExitCode   int      `json:"exitCode"`
	WorkDir    string   `json:"workDir"`
	TRES       string   `json:"tres"`
	FailedNode string   `json:"failedNode,omitempty"`
	TemplateID string   `json:"templateId"`
}

type ListJobsQuery struct {
	ClusterID        string
	TemplateOverride string
	Options          slurm.ListJobsOptions
}

// JobRecordPage is one page of ListJobs results (see slurm.JobPage).
type JobRecordPage struct {
	Jobs    []JobRecord
	Total   int
	HasMore bool
}

type CatalogService struct {
	settings     *settings.Settings
	repoProvider RepositoryProvider
}

func NewCatalogService(cfg *settings.Settings, repoProvider RepositoryProvider) *CatalogService {
	return &CatalogService{
		settings:     cfg,
		repoProvider: repoProvider,
	}
}

func (s *CatalogService) ListClusters(user *backend.User) []ClusterSummary {
	clusters := make([]ClusterSummary, 0, len(s.settings.Clusters))
	for _, cluster := range s.settings.Clusters {
		if !isClusterAccessible(cluster, user) {
			continue
		}
		clusters = append(clusters, ClusterSummary{
			ID:                    cluster.ID,
			DisplayName:           cluster.DisplayName,
			SlurmClusterName:      cluster.SlurmClusterName,
			MetricsDatasourceUID:  cluster.MetricsDatasourceUID,
			MetricsType:           cluster.MetricsType,
			AggregationNodeLabels: cluster.AggregationNodeLabels,
			InstanceLabel:         cluster.InstanceLabel,
			NodeMatcherMode:       cluster.NodeMatcherMode,
			DefaultTemplateID:     cluster.DefaultTemplateID,
			MetricsFilterLabel:    cluster.MetricsFilterLabel,
			MetricsFilterValue:    cluster.MetricsFilterValue,
			CPUUtilizationExpr:    cluster.CPUUtilizationExpr,
			GPUUtilizationExpr:    cluster.GPUUtilizationExpr,
		})
	}
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].DisplayName < clusters[j].DisplayName
	})
	return clusters
}

func (s *CatalogService) ListJobs(ctx context.Context, user *backend.User, query ListJobsQuery) (JobRecordPage, error) {
	cluster, err := s.getCluster(query.ClusterID, user)
	if err != nil {
		return JobRecordPage{}, err
	}
	repo, err := s.repoProvider(cluster)
	if err != nil {
		return JobRecordPage{}, fmt.Errorf("creating repository for cluster %s: %w", cluster.ID, err)
	}
	page, err := repo.ListJobs(ctx, query.Options)
	if err != nil {
		return JobRecordPage{}, err
	}

	result := make([]JobRecord, 0, len(page.Jobs))
	for _, job := range page.Jobs {
		result = append(result, jobRecordFromSlurm(job, cluster, query.TemplateOverride))
	}
	return JobRecordPage{Jobs: result, Total: page.Total, HasMore: page.HasMore}, nil
}

func (s *CatalogService) ListMetadataValues(
	ctx context.Context,
	user *backend.User,
	clusterID string,
	opts slurm.ListMetadataValuesOptions,
) ([]string, error) {
	cluster, err := s.getCluster(clusterID, user)
	if err != nil {
		return nil, err
	}
	repo, err := s.repoProvider(cluster)
	if err != nil {
		return nil, fmt.Errorf("creating repository for cluster %s: %w", cluster.ID, err)
	}
	return repo.ListMetadataValues(ctx, opts)
}

func (s *CatalogService) Queue(ctx context.Context, clusterID string, user *backend.User, filter slurm.JobFilter, from, to int64) (slurm.QueueSnapshot, error) {
	cluster, err := s.getCluster(clusterID, user)
	if err != nil {
		return slurm.QueueSnapshot{}, err
	}
	repo, err := s.repoProvider(cluster)
	if err != nil {
		return slurm.QueueSnapshot{}, fmt.Errorf("creating repository for cluster %s: %w", cluster.ID, err)
	}
	return repo.Queue(ctx, filter, from, to)
}

func (s *CatalogService) NodeHealth(
	ctx context.Context,
	clusterID string,
	user *backend.User,
	from, to int64,
) (*NodeHealthPayload, error) {
	cluster, err := s.getCluster(clusterID, user)
	if err != nil {
		return nil, err
	}
	repo, err := s.repoProvider(cluster)
	if err != nil {
		return nil, fmt.Errorf("creating repository for cluster %s: %w", cluster.ID, err)
	}
	jobs, truncated, err := repo.ListNodeStatsJobs(ctx, from, to, nodeHealthJobLimit)
	if err != nil {
		return nil, err
	}
	nodes, baseline := ComputeNodeHealth(jobs)
	return &NodeHealthPayload{
		Cluster: ClusterRef{ID: cluster.ID, Name: cluster.DisplayName},
		Window: NodeHealthWindow{
			From: from,
			To:   to,
		},
		Baseline:  baseline,
		Truncated: truncated,
		Nodes:     nodes,
	}, nil
}

func (s *CatalogService) JobRuns(ctx context.Context, user *backend.User, clusterID string, jobID uint32, selected int64) ([]slurm.Run, error) {
	cluster, err := s.getCluster(clusterID, user)
	if err != nil {
		return nil, err
	}
	repo, err := s.repoProvider(cluster)
	if err != nil {
		return nil, fmt.Errorf("creating repository for cluster %s: %w", cluster.ID, err)
	}
	return repo.JobRuns(ctx, jobID, selected)
}

func (s *CatalogService) GetJob(ctx context.Context, user *backend.User, clusterID string, jobID uint32, templateOverride string, submitTime *int64) (*JobRecord, error) {
	cluster, err := s.getCluster(clusterID, user)
	if err != nil {
		return nil, err
	}
	repo, err := s.repoProvider(cluster)
	if err != nil {
		return nil, fmt.Errorf("creating repository for cluster %s: %w", cluster.ID, err)
	}
	job, err := repo.GetJob(ctx, jobID, submitTime)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, nil
	}

	record := jobRecordFromSlurm(*job, cluster, templateOverride)
	return &record, nil
}

func (s *CatalogService) getCluster(clusterID string, user *backend.User) (settings.ClusterProfile, error) {
	for _, cluster := range s.settings.Clusters {
		if cluster.ID != clusterID {
			continue
		}
		if !isClusterAccessible(cluster, user) {
			return settings.ClusterProfile{}, ErrForbidden
		}
		return cluster, nil
	}
	return settings.ClusterProfile{}, ErrClusterNotFound
}

func isClusterAccessible(cluster settings.ClusterProfile, user *backend.User) bool {
	if user == nil {
		return false
	}
	if !cluster.AccessRule.AllowsRole(user.Role) {
		return false
	}
	if !cluster.AccessRule.AllowsUser(user.Login) {
		return false
	}
	return true
}

func jobRecordFromSlurm(job slurm.Job, cluster settings.ClusterProfile, templateOverride string) JobRecord {
	return JobRecord{
		ClusterID:  cluster.ID,
		JobID:      job.JobID,
		Name:       job.Name,
		User:       job.User,
		Account:    job.Account,
		Partition:  job.Partition,
		State:      job.State,
		Nodes:      job.Nodes,
		NodeList:   job.NodeList,
		NodeCount:  job.NodeCount,
		GPUsTotal:  job.GPUsTotal,
		SubmitTime: job.SubmitTime,
		StartTime:  job.StartTime,
		EndTime:    job.EndTime,
		ExitCode:   job.ExitCode,
		WorkDir:    job.WorkDir,
		TRES:       job.TRES,
		FailedNode: job.FailedNode,
		TemplateID: templates.SelectTemplateID(job, cluster, templateOverride),
	}
}
