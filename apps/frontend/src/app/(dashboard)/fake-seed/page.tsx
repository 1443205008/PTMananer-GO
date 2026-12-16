'use client';

import React, { useEffect, useState } from 'react';
import { Sprout, Square, Trash2, Loader2, Clock, CheckCircle2, AlertCircle, RefreshCw, X, Filter, Zap } from 'lucide-react';
import { useFakeSeedJobs, useStopFakeSeed, useRemoveFakeSeed, useBatchRemoveFakeSeed } from '@/hooks/use-fake-seed';
import { useAccounts } from '@/hooks/use-accounts';
import { useSettings } from '@/hooks/use-settings';
import { formatBytes, formatBonusRate, formatRelativeTime } from '@/lib/formatters';
import { cn } from '@/lib/utils';
import type { FakeSeedJob, FakeSeedStatus } from '@/types/api';

const STATUS: Record<string, { label: string; icon: React.ReactNode; cls: string }> = {
  RUNNING: { label: '保种中', icon: <Sprout className="h-3.5 w-3.5" />, cls: 'text-success' },
  STOPPED: { label: '已停止', icon: <Square className="h-3.5 w-3.5" />,  cls: 'text-fg-subtle' },
  ERROR:   { label: '错误',   icon: <AlertCircle className="h-3.5 w-3.5" />, cls: 'text-danger' },
};

const STATUS_OPTIONS: { value: FakeSeedStatus | ''; label: string }[] = [
  { value: '', label: '全部状态' },
  { value: 'RUNNING', label: '保种中' },
  { value: 'STOPPED', label: '已停止' },
  { value: 'ERROR', label: '错误' },
];

export default function FakeSeedPage() {
  const [accountId, setAccountId] = useState('');
  const [status, setStatus] = useState<FakeSeedStatus | ''>('');
  const [page, setPage] = useState(1);
  const { data: settings } = useSettings();
  const pageSize = settings?.defaultPageSize ?? 20;
  const { data: result, isLoading, refetch, isFetching } = useFakeSeedJobs({
    accountId: accountId || undefined,
    status: status || undefined,
    page,
    limit: pageSize,
  });
  const { data: accounts } = useAccounts();

  const batchRemove = useBatchRemoveFakeSeed();
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const jobs = result?.data ?? [];
  const totalPages = result ? Math.max(1, Math.ceil(result.total / result.limit)) : 1;
  const currentPage = Math.min(page, totalPages);
  const running = result?.runningCount ?? 0;
  const totalCount = result?.totalCount ?? 0;
  const filteredTotal = result?.total ?? 0;

  // 数据刷新或删除后，剔除当前页已不存在的选中项
  useEffect(() => {
    if (!result) return;
    const ids = new Set(result.data.map((j) => j.id));
    setSelected((prev) => {
      const next = new Set([...prev].filter((id) => ids.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, [result]);

  useEffect(() => {
    if (result && page > totalPages) setPage(totalPages);
  }, [result, page, totalPages]);

  const allSelected = jobs.length > 0 && jobs.every((j) => selected.has(j.id));

  const toggle = (id: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id); else next.add(id);
      return next;
    });
  const toggleAll = () =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (allSelected) {
        jobs.forEach((j) => next.delete(j.id));
      } else {
        jobs.forEach((j) => next.add(j.id));
      }
      return next;
    });

  const handleBatchDelete = async () => {
    if (!selected.size) return;
    if (!window.confirm(`确定删除选中的 ${selected.size} 个保种任务吗？运行中的任务会被停止。`)) return;
    await batchRemove.mutateAsync([...selected]);
    setSelected(new Set());
  };

  return (
    <div className="space-y-4 sm:space-y-6">
      <div className="page-header">
        <div className="min-w-0">
          <h2 className="text-lg font-semibold text-fg">保种管理</h2>
          <p className="mt-0.5 text-sm text-fg-subtle">
            {running} 个运行中 · 共 {totalCount} 个任务
            {status ? ` · 当前筛选 ${filteredTotal} 个` : ''}
          </p>
        </div>
        <div className="flex items-center gap-2 sm:shrink-0">
          <button onClick={() => void refetch()} className="btn-toolbar flex-1 sm:flex-none">
            <RefreshCw className={cn('h-3.5 w-3.5', isFetching && 'animate-spin')} />
            刷新
          </button>
        </div>
      </div>

      {/* Filters */}
      <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
        <div className="flex items-center gap-2">
          <Filter className="h-3.5 w-3.5 shrink-0 text-fg-subtle" />
          <select
            value={accountId}
            onChange={(event) => { setAccountId(event.target.value); setPage(1); setSelected(new Set()); }}
            className="field sm:w-auto sm:max-w-56"
          >
            <option value="">全部站点账号</option>
            {accounts?.map((account) => (
              <option key={account.id} value={account.id}>
                {account.siteName} · {account.accountName}
              </option>
            ))}
          </select>
        </div>
        <div className="seg-bar">
          {STATUS_OPTIONS.map((opt) => (
            <button
              key={opt.value}
              onClick={() => { setStatus(opt.value); setPage(1); setSelected(new Set()); }}
              className={cn('seg-btn', status === opt.value ? 'seg-btn-active' : 'seg-btn-idle')}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      {jobs.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <label className="flex cursor-pointer items-center gap-2 text-fg-subtle">
            <input type="checkbox" checked={allSelected} onChange={toggleAll}
              className="h-4 w-4 cursor-pointer accent-accent" />
            <span>{totalPages > 1 ? '全选本页' : '全选'}</span>
          </label>
          {selected.size > 0 && (
            <>
              <span className="text-fg-subtle">已选 {selected.size} 项</span>
              <button onClick={() => void handleBatchDelete()}
                disabled={batchRemove.isPending}
                className="btn-toolbar text-danger">
                {batchRemove.isPending
                  ? <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  : <Trash2 className="h-3.5 w-3.5" />}
                批量删除
              </button>
              <button onClick={() => setSelected(new Set())} className="btn-toolbar">
                <X className="h-3.5 w-3.5" />取消选择
              </button>
            </>
          )}
        </div>
      )}

      {isLoading ? <FakeSeedSkeleton /> : !result || result.totalCount === 0 ? <EmptyState /> : (
        result.total === 0 ? (
          <div className="flex min-h-[240px] flex-col items-center justify-center gap-3 text-center">
            <p className="text-sm text-fg-subtle">没有符合筛选条件的保种任务</p>
            <button onClick={() => { setStatus(''); setPage(1); setSelected(new Set()); }} className="btn-toolbar">
              <X className="h-3.5 w-3.5" />清除筛选
            </button>
          </div>
        ) : jobs.length === 0 ? <FakeSeedSkeleton /> : (
          <>
            <div className="space-y-2">
              {jobs.map((job) => <JobRow key={job.id} job={job} checked={selected.has(job.id)} onToggle={() => toggle(job.id)} />)}
            </div>
            {totalPages > 1 && (
              <div className="flex items-center justify-center gap-3">
                <button
                  onClick={() => { setSelected(new Set()); setPage(Math.max(1, currentPage - 1)); }}
                  disabled={currentPage <= 1}
                  className="btn-toolbar min-w-[88px]"
                >
                  上一页
                </button>
                <span className="shrink-0 text-xs tabular-nums text-fg-subtle">
                  {currentPage} / {totalPages}
                </span>
                <button
                  onClick={() => { setSelected(new Set()); setPage(Math.min(totalPages, currentPage + 1)); }}
                  disabled={currentPage >= totalPages}
                  className="btn-toolbar min-w-[88px]"
                >
                  下一页
                </button>
              </div>
            )}
          </>
        )
      )}
    </div>
  );
}

function JobRow({ job, checked, onToggle }: {
  job: FakeSeedJob; checked: boolean; onToggle: () => void;
}) {
  const stop = useStopFakeSeed();
  const remove = useRemoveFakeSeed();
  const cfg = STATUS[job.status] ?? STATUS.STOPPED;

  const nextIn = job.nextReportAt
    ? Math.max(0, Math.round((new Date(job.nextReportAt).getTime() - Date.now()) / 1000))
    : null;

  return (
    <div className={cn(
      'bento-card flex flex-col gap-2 p-3.5 sm:flex-row sm:items-center sm:gap-3 sm:p-4',
      checked && 'ring-1 ring-accent',
    )}>
      <div className="flex min-w-0 flex-1 items-start gap-3 sm:items-center">
        <input type="checkbox" checked={checked} onChange={onToggle}
          aria-label="选择任务"
          className="mt-0.5 h-4 w-4 shrink-0 cursor-pointer accent-accent sm:mt-0" />
        <div className={cn('mt-0.5 shrink-0 sm:mt-0', cfg.cls)}>{cfg.icon}</div>
        <div className="flex-1 min-w-0">
          <p className="truncate text-sm font-medium text-fg">{job.torrentName}</p>
          <div className="flex flex-wrap gap-x-2 gap-y-0.5 text-xs text-fg-subtle mt-0.5 sm:gap-x-3">
            <span className={cn('whitespace-nowrap', cfg.cls)}>{cfg.label}</span>
            <span className="break-anywhere min-w-0 text-accent">
              {job.siteName ?? job.siteCode ?? '未知站点'} · {job.accountName ?? job.accountId}
            </span>
            <span className="whitespace-nowrap">{formatBytes(BigInt(job.totalSize))}</span>
            {job.bonusDelta != null && (
              <span
                className="flex items-center gap-0.5 whitespace-nowrap text-accent-violet"
                title={`按当前时魔基线和 M-Team 公式估算，该种子每小时约贡献 ${formatBonusRate(job.bonusDelta)} 魔力${job.status === 'RUNNING' ? '（含官方种子加成）' : '（若保持保种，含官方种子加成）'}`}
              >
                <Zap className="h-3 w-3 shrink-0" />约 {formatBonusRate(job.bonusDelta)}/h
              </span>
            )}
            {job.lastReportAt && (
              <span className="whitespace-nowrap">上次上报 {formatRelativeTime(job.lastReportAt)}</span>
            )}
            {nextIn !== null && job.status === 'RUNNING' && (
              <span className="flex items-center gap-0.5 whitespace-nowrap">
                <Clock className="h-3 w-3 shrink-0" />{nextIn}s 后上报
              </span>
            )}
            {job.status === 'RUNNING' && (
              <span className="flex items-center gap-0.5 whitespace-nowrap text-success">
                <CheckCircle2 className="h-3 w-3 shrink-0" />每 {job.interval}s
              </span>
            )}
            {job.errorMessage && (
              <span className="break-anywhere line-clamp-2 w-full min-w-0 text-danger sm:w-auto">
                {job.errorMessage}
              </span>
            )}
          </div>
        </div>
      </div>
      <div className="-mr-1 flex shrink-0 items-center justify-end gap-0.5 sm:mr-0 sm:gap-1">
        {job.status === 'RUNNING' && (
          <button onClick={() => void stop.mutateAsync(job.id)}
            disabled={stop.isPending}
            title="停止保种"
            className="icon-btn hover:bg-warning/10 hover:text-warning">
            {stop.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : <Square className="h-4 w-4" />}
          </button>
        )}
        <button onClick={() => void remove.mutateAsync(job.id)}
          disabled={remove.isPending}
          title="删除任务"
          className="icon-btn hover:bg-danger/10 hover:text-danger">
          {remove.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : <Trash2 className="h-4 w-4" />}
        </button>
      </div>
    </div>
  );
}

function EmptyState() {
  return (
    <div className="flex min-h-[300px] flex-col items-center justify-center gap-3 text-center">
      <div className="flex h-12 w-12 items-center justify-center rounded-full bg-success/10">
        <Sprout className="h-6 w-6 text-success" />
      </div>
      <p className="text-sm font-medium text-fg">暂无保种任务</p>
      <p className="text-xs text-fg-subtle">在搜索页面找到种子后点击「保种」按钮创建任务</p>
    </div>
  );
}

function FakeSeedSkeleton() {
  return (
    <div className="space-y-2">
      {Array.from({ length: 3 }).map((_, i) => (
        <div key={i} className="h-28 animate-pulse rounded-xl bg-bg-card sm:h-16" />
      ))}
    </div>
  );
}
