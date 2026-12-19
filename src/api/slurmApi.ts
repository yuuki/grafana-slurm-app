import { SelectableValue } from '@grafana/data';
import { getBackendSrv } from '@grafana/runtime';
import { PLUGIN_ID } from '../constants';
import {
  AutoFilterMetricsRequest,
  AutoFilterMetricsResponse,
  GrafanaOrgUserSummary,
  JobRecord,
  JobRun,
  LinkedDashboardSummary,
  ListClustersResponse,
  ListJobMetadataOptionsParams,
  ListJobMetadataOptionsResponse,
  ListJobsParams,
  ListJobsResponse,
  ListTemplatesResponse,
  QueueSnapshot,
} from './types';

const BASE_URL = `/api/plugins/${PLUGIN_ID}/resources`;

function buildResourceUrl(path: string, params: Record<string, unknown>): string {
  const searchParams = new URLSearchParams();
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== '') {
      searchParams.set(key, String(value));
    }
  });
  const query = searchParams.toString();
  return `${BASE_URL}${path}${query ? `?${query}` : ''}`;
}

export async function listClusters(): Promise<ListClustersResponse> {
  return getBackendSrv().get(`${BASE_URL}/api/clusters`);
}

export async function listTemplates(): Promise<ListTemplatesResponse> {
  return getBackendSrv().get(`${BASE_URL}/api/templates`);
}

export async function listJobs(params: ListJobsParams): Promise<ListJobsResponse> {
  return getBackendSrv().get(buildResourceUrl('/api/jobs', params as unknown as Record<string, unknown>));
}

export async function getQueue({ limit, cursor, ...filters }: ListJobsParams): Promise<QueueSnapshot> {
  return getBackendSrv().get(buildResourceUrl('/api/jobs/queue', filters));
}

export async function listJobMetadataOptions(params: ListJobMetadataOptionsParams): Promise<ListJobMetadataOptionsResponse> {
  return getBackendSrv().get(buildResourceUrl('/api/jobs/metadata/options', params as unknown as Record<string, unknown>));
}

export async function getJobRuns(clusterId: string, jobId: number, submitTime: number): Promise<JobRun[]> {
  return getBackendSrv().get(buildResourceUrl(`/api/jobs/${clusterId}/${jobId}/runs`, { submitTime }));
}

export async function getJob(
  clusterId: string,
  jobId: number | string,
  template?: string,
  submitTime?: number
): Promise<JobRecord> {
  const searchParams = new URLSearchParams();
  if (template) {
    searchParams.set('template', template);
  }
  if (submitTime !== undefined) {
    searchParams.set('submitTime', String(submitTime));
  }
  const query = searchParams.toString();
  const url = `${BASE_URL}/api/jobs/${clusterId}/${jobId}${query ? `?${query}` : ''}`;
  return getBackendSrv().get(url);
}

export interface ExportPanelDef {
  title: string;
  expr: string;
  legendFormat: string;
  unit?: string;
}

export async function exportDashboard(payload: {
  clusterId: string;
  jobId: number;
  submitTime?: number;
  template?: string;
  folderUid?: string;
  panels?: ExportPanelDef[];
}) {
  const dashboardPayload = await getBackendSrv().post(`${BASE_URL}/api/dashboards/export`, payload);
  return getBackendSrv().post('/api/dashboards/db', dashboardPayload);
}

export interface GrafanaFolder {
  uid: string;
  title: string;
}

export async function listGrafanaFolders(): Promise<GrafanaFolder[]> {
  return getBackendSrv().get('/api/folders');
}

const GENERAL_FOLDER_OPTION: SelectableValue<string> = { label: 'General', value: '' };

export async function loadFolderOptions(): Promise<Array<SelectableValue<string>>> {
  const folders = await listGrafanaFolders();
  return [GENERAL_FOLDER_OPTION, ...folders.map((f) => ({ label: f.title, value: f.uid }))];
}

export async function autoFilterMetrics(payload: AutoFilterMetricsRequest): Promise<AutoFilterMetricsResponse> {
  return getBackendSrv().post(`${BASE_URL}/api/metrics/auto-filter`, payload);
}

interface DashboardSearchResult {
  uid?: string;
  title?: string;
  url?: string;
  tags?: unknown;
}

interface GrafanaOrgUserSearchResult {
  login?: unknown;
}

function hasLogin(result: GrafanaOrgUserSearchResult): result is { login: string } {
  return typeof result.login === 'string';
}

export async function listGrafanaOrgUsers(): Promise<GrafanaOrgUserSummary[]> {
  const results = await getBackendSrv().get<GrafanaOrgUserSearchResult[]>('/api/org/users');
  const seen = new Set<string>();

  return results
    .filter(hasLogin)
    .map((result) => result.login.trim())
    .filter((login) => {
      if (!login || seen.has(login)) {
        return false;
      }
      seen.add(login);
      return true;
    })
    .sort((left, right) => left.localeCompare(right))
    .map((login) => ({
      login,
      displayLabel: login,
    }));
}

export async function listLinkableDashboards(tag: string): Promise<LinkedDashboardSummary[]> {
  const searchParams = new URLSearchParams({
    type: 'dash-db',
    tag,
  });

  const results = await getBackendSrv().get<DashboardSearchResult[]>(`/api/search?${searchParams.toString()}`);

  return results
    .filter((result): result is Required<Pick<DashboardSearchResult, 'uid' | 'title' | 'url'>> & DashboardSearchResult => {
      return typeof result.uid === 'string' && typeof result.title === 'string' && typeof result.url === 'string';
    })
    .map((result) => ({
      uid: result.uid,
      title: result.title,
      url: result.url,
      tags: Array.isArray(result.tags) ? result.tags.filter((tagItem): tagItem is string => typeof tagItem === 'string') : [],
    }));
}
