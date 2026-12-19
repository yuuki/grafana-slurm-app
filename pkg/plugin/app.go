package plugin

import (
	"context"
	"net/http"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/backend/instancemgmt"
	"github.com/grafana/grafana-plugin-sdk-go/backend/log"
	"github.com/grafana/grafana-plugin-sdk-go/backend/resource/httpadapter"

	"github.com/yuuki/grafana-slurm-app/pkg/plugin/settings"
)

type App struct {
	backend.CallResourceHandler
	settings               *settings.Settings
	repoManager            *RepositoryManager
	catalog                *CatalogService
	metricSifterHTTPClient *http.Client
}

func NewApp(ctx context.Context, appSettings backend.AppInstanceSettings) (instancemgmt.Instance, error) {
	cfg, err := settings.Parse(appSettings)
	if err != nil {
		return nil, err
	}

	repoManager := NewRepositoryManager(cfg)

	app := &App{
		settings:               cfg,
		repoManager:            repoManager,
		catalog:                NewCatalogService(cfg, repoManager.RepositoryForCluster),
		metricSifterHTTPClient: &http.Client{Timeout: 10 * time.Second},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/clusters", app.handleListClusters)
	mux.HandleFunc("GET /api/nodes/health", app.handleNodeHealth)
	mux.HandleFunc("GET /api/jobs", app.handleListJobs)
	mux.HandleFunc("GET /api/jobs/queue", app.handleQueue)
	mux.HandleFunc("GET /api/jobs/metadata/options", app.handleListJobMetadataOptions)
	mux.HandleFunc("GET /api/jobs/{clusterId}/{jobId}", app.handleGetJob)
	mux.HandleFunc("GET /api/jobs/{clusterId}/{jobId}/runs", app.handleJobRuns)
	mux.HandleFunc("GET /api/templates", app.handleListTemplates)
	mux.HandleFunc("POST /api/dashboards/export", app.handleExportDashboard)
	mux.HandleFunc("POST /api/metrics/auto-filter", app.handleAutoFilterMetrics)

	app.CallResourceHandler = httpadapter.New(mux)

	return app, nil
}

func (a *App) Dispose() {
	if a.repoManager != nil {
		_ = a.repoManager.Close() // Dispose cannot report errors; the instance is being discarded.
	}
}

func (a *App) CheckHealth(ctx context.Context, req *backend.CheckHealthRequest) (*backend.CheckHealthResult, error) {
	if len(a.settings.Clusters) == 0 {
		return &backend.CheckHealthResult{
			Status:  backend.HealthStatusError,
			Message: "No clusters configured. Please configure at least one Slurm cluster.",
		}, nil
	}

	if err := a.repoManager.Ping(ctx); err != nil {
		log.DefaultLogger.Error("Failed to connect to one or more slurmdbd databases", "error", err)
		return &backend.CheckHealthResult{
			Status:  backend.HealthStatusError,
			Message: "Unable to connect to one or more slurmdbd databases. Check the plugin logs for details.",
		}, nil
	}

	return &backend.CheckHealthResult{
		Status:  backend.HealthStatusOk,
		Message: "Connected to configured slurmdbd database(s) successfully.",
	}, nil
}
