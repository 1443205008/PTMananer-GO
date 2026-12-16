import apiClient from '@/lib/api-client';
import type { FakeSeedJob, FakeSeedJobListResponse, FakeSeedStatus } from '@/types/api';

export interface FetchFakeSeedJobsParams {
  accountId?: string;
  status?: FakeSeedStatus;
  page?: number;
  limit?: number;
}

export async function listFakeSeedJobs(
  params: FetchFakeSeedJobsParams = {},
): Promise<FakeSeedJobListResponse> {
  const query: Record<string, string | number> = {};
  if (params.accountId) query.accountId = params.accountId;
  if (params.status) query.status = params.status;
  if (params.page) query.page = params.page;
  if (params.limit) query.limit = params.limit;
  const { data } = await apiClient.get<FakeSeedJobListResponse>('/v1/fake-seed', {
    params: query,
  });
  return data;
}

export async function listRunningFakeSeedIds(accountId?: string): Promise<string[]> {
  const { data } = await apiClient.get<string[]>('/v1/fake-seed/running-ids', {
    params: accountId ? { accountId } : undefined,
  });
  return data;
}

export async function startFakeSeed(
  accountId: string, torrentId: string, torrentName: string,
): Promise<FakeSeedJob> {
  const { data } = await apiClient.post<FakeSeedJob>('/v1/fake-seed', {
    accountId, torrentId, torrentName,
  });
  return data;
}

export async function stopFakeSeed(id: string): Promise<{ id: string; status: string }> {
  const { data } = await apiClient.delete(`/v1/fake-seed/${id}/stop`);
  return data;
}

export async function removeFakeSeed(id: string): Promise<{ id: string }> {
  const { data } = await apiClient.delete(`/v1/fake-seed/${id}`);
  return data;
}

export async function batchRemoveFakeSeed(
  ids: string[],
): Promise<{ ids: string[]; deleted: number }> {
  const { data } = await apiClient.post('/v1/fake-seed/batch-delete', { ids });
  return data;
}
