import { buildCompareRoute, buildJobRoute } from '../../constants';

export function navigateToJobPage(clusterId: string, jobId: number | string, submitTime?: number) {
  window.location.assign(buildJobRoute(clusterId, jobId, submitTime));
}

export function navigateToLinkedDashboard(url: string) {
  window.location.assign(url);
}

export function navigateToComparePage(params: URLSearchParams) {
  window.location.assign(buildCompareRoute(params));
}
