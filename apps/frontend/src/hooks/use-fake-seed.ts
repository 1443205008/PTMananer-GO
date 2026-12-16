'use client';

import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import {
  listFakeSeedJobs, listRunningFakeSeedIds, startFakeSeed, stopFakeSeed, removeFakeSeed, batchRemoveFakeSeed,
  type FetchFakeSeedJobsParams, type StartFakeSeedMeta,
} from '@/lib/api/fake-seed';

const KEY = ['fake-seed'];

export function useFakeSeedJobs(params: FetchFakeSeedJobsParams = {}) {
  return useQuery({
    queryKey: [...KEY, params],
    queryFn: () => listFakeSeedJobs(params),
    refetchInterval: 15_000, // 每15秒刷新一次状态
  });
}

export function useRunningFakeSeedIds(accountId?: string) {
  return useQuery({
    queryKey: [...KEY, 'running-ids', accountId],
    queryFn: () => listRunningFakeSeedIds(accountId),
    refetchInterval: 15_000,
  });
}

export function useStartFakeSeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ accountId, torrentId, torrentName, meta }: {
      accountId: string; torrentId: string; torrentName: string; meta?: StartFakeSeedMeta;
    }) => startFakeSeed(accountId, torrentId, torrentName, meta),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: KEY });
      void qc.invalidateQueries({ queryKey: ['search-torrents'] });
    },
  });
}

export function useStopFakeSeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => stopFakeSeed(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: KEY }),
  });
}

export function useRemoveFakeSeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => removeFakeSeed(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: KEY }),
  });
}

export function useBatchRemoveFakeSeed() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (ids: string[]) => batchRemoveFakeSeed(ids),
    onSuccess: () => void qc.invalidateQueries({ queryKey: KEY }),
  });
}
