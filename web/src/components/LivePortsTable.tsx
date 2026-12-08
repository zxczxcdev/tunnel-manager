import React, { useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BookmarkCheck,
  BookmarkPlus,
  Check,
  Code2,
  Copy,
  ExternalLink,
  FolderOpen,
  Globe,
  Link2,
  Loader2,
  Power,
  QrCode,
  ShieldOff,
  Terminal,
  XCircle,
} from 'lucide-react';
import type { Category, PortEntry } from '../types';

interface LivePortsTableProps {
  ports: PortEntry[];
  busyPort: number | null;
  onStartQuickTunnel: (port: number) => void;
  onStopQuickTunnel: (port: number) => void;
  onAssignDomain: (entry: PortEntry) => void;
  onPinProject: (entry: PortEntry) => void;
  onKillPort: (entry: PortEntry) => void;
  onEradicateProject: (entry: PortEntry) => void;
  onOpenOS: (action: 'explorer' | 'vscode' | 'terminal', path: string) => void;
  onShowQR: (url: string, title: string) => void;
}

type FilterMode = 'dev' | 'tunneled' | 'conflicts' | 'database' | 'all';
type SortField = 'port' | 'projectName' | 'workingDir' | 'memoryBytes';
type SortDirection = 'asc' | 'desc';

function formatMemory(bytes: number): string {
  if (!bytes) return '—';
  const mb = bytes / (1024 * 1024);
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
  return `${Math.round(mb)} MB`;
}

function formatUptime(startedAt?: string): string {
  if (!startedAt) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(startedAt).getTime()) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ${Math.floor((diffSec % 3600) / 60)}m`;
  return `${Math.floor(diffSec / 86400)}d ${Math.floor((diffSec % 86400) / 3600)}h`;
}

function stackBadgeClass(stack: string, category: Category): string {
  if (category === 'database') return 'bg-purple-500/15 text-purple-300 border-purple-500/30';
  const s = stack.toLowerCase();
  if (s.includes('next') || s.includes('vite') || s.includes('node') || s.includes('bun')) {
    return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30';
  }
  if (s.includes('python') || s.includes('fastapi') || s.includes('uvicorn') || s.includes('django')) {
    return 'bg-sky-500/15 text-sky-300 border-sky-500/30';
  }
  if (s.includes('go') || s.includes('rust')) {
    return 'bg-cyan-500/15 text-cyan-300 border-cyan-500/30';
  }
  return 'bg-slate-800 text-slate-300 border-slate-700';
}

export const LivePortsTable: React.FC<LivePortsTableProps> = ({
  ports,
  busyPort,
  onStartQuickTunnel,
  onStopQuickTunnel,
  onAssignDomain,
  onPinProject,
  onKillPort,
  onEradicateProject,
  onOpenOS,
  onShowQR,
}) => {
  const [filter, setFilter] = useState<FilterMode>('dev');
  const [sortField, setSortField] = useState<SortField>('port');
  const [sortDir, setSortDir] = useState<SortDirection>('asc');
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const toggleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDir((prev) => (prev === 'asc' ? 'desc' : 'asc'));
    } else {
      setSortField(field);
      setSortDir(field === 'memoryBytes' ? 'desc' : 'asc');
    }
  };

  const renderSortIcon = (field: SortField) => {
    if (sortField !== field) {
      return <ArrowUpDown className="w-3.5 h-3.5 opacity-45" aria-hidden="true" />;
    }
    return sortDir === 'asc' ? (
      <ArrowUp className="w-3.5 h-3.5 text-orange-400" aria-hidden="true" />
    ) : (
      <ArrowDown className="w-3.5 h-3.5 text-orange-400" aria-hidden="true" />
    );
  };

  const getAriaSort = (field: SortField): 'ascending' | 'descending' | 'none' => {
    if (sortField !== field) return 'none';
    return sortDir === 'asc' ? 'ascending' : 'descending';
  };

  const copyText = (key: string, value: string) => {
    navigator.clipboard.writeText(value);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey((prev) => (prev === key ? null : prev)), 1600);
  };

  const filtered = ports.filter((p) => {
    switch (filter) {
      case 'dev':
        return p.category === 'dev';
      case 'tunneled':
        return p.tunnels.length > 0;
      case 'conflicts':
        return p.hasConflict;
      case 'database':
        return p.category === 'database';
      case 'all':
        return true;
    }
  });

  const sorted = useMemo(() => {
    const arr = [...filtered];
    arr.sort((a, b) => {
      let cmp = 0;
      switch (sortField) {
        case 'projectName':
          cmp = a.projectName.localeCompare(b.projectName, 'vi', {
            sensitivity: 'base',
            numeric: true,
          });
          break;
        case 'workingDir':
          cmp = (a.workingDir || '').localeCompare(b.workingDir || '', 'vi', {
            sensitivity: 'base',
            numeric: true,
          });
          break;
        case 'memoryBytes':
          cmp = a.memoryBytes - b.memoryBytes;
          break;
        case 'port':
        default:
          cmp = a.port - b.port;
          break;
      }
      if (cmp === 0) {
        cmp = a.port - b.port || a.pid - b.pid;
      }
      return sortDir === 'asc' ? cmp : -cmp;
    });
    return arr;
  }, [filtered, sortField, sortDir]);

  const counts = {
    dev: ports.filter((p) => p.category === 'dev').length,
    tunneled: ports.filter((p) => p.tunnels.length > 0).length,
    conflicts: ports.filter((p) => p.hasConflict).length,
    database: ports.filter((p) => p.category === 'database').length,
    all: ports.length,
  };

  const filterButtons: { id: FilterMode; label: string; count: number; alert?: boolean }[] = [
    { id: 'dev', label: 'Dự án Dev', count: counts.dev },
    { id: 'tunneled', label: 'Đang Public Tunnel', count: counts.tunneled },
    { id: 'conflicts', label: 'Xung đột Port', count: counts.conflicts, alert: counts.conflicts > 0 },
    { id: 'database', label: 'Databases', count: counts.database },
    { id: 'all', label: 'Tất cả Hệ thống', count: counts.all },
  ];

  return (
    <div className="space-y-3">
      {/* Filter pills & quick sort */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5" role="tablist" aria-label="Bộ lọc loại port">
          {filterButtons.map((fb) => {
            const active = filter === fb.id;
            return (
              <button
                key={fb.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setFilter(fb.id)}
                className={`cursor-pointer inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors focus:outline-none focus:ring-2 focus:ring-orange-500 ${
                  active
                    ? 'bg-orange-500 text-slate-950 border-orange-400 font-semibold'
                    : fb.alert
                      ? 'bg-red-500/15 text-red-300 border-red-500/40 hover:bg-red-500/25'
                      : 'bg-[#1B2336] text-slate-300 border-slate-800 hover:bg-slate-800'
                }`}
              >
                <span>{fb.label}</span>
                <span
                  className={`px-1.5 py-0.2 rounded-md font-mono text-[11px] ${
                    active ? 'bg-slate-950/20 text-slate-950' : 'bg-slate-900/90 text-slate-400'
                  }`}
                >
                  {fb.count}
                </span>
              </button>
            );
          })}
        </div>

        <div className="flex items-center gap-1.5 text-xs">
          <span className="text-slate-400 hidden sm:inline">Sắp xếp:</span>
          <button
            type="button"
            onClick={() => toggleSort('projectName')}
            className={`cursor-pointer inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border transition-colors ${
              sortField === 'projectName'
                ? 'bg-slate-800 text-orange-300 border-orange-500/40 font-semibold'
                : 'bg-[#1B2336] text-slate-300 border-slate-800 hover:bg-slate-800'
            }`}
          >
            <span>Tên Dự Án</span>
            {renderSortIcon('projectName')}
          </button>
          <button
            type="button"
            onClick={() => toggleSort('port')}
            className={`cursor-pointer inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border transition-colors ${
              sortField === 'port'
                ? 'bg-slate-800 text-orange-300 border-orange-500/40 font-semibold'
                : 'bg-[#1B2336] text-slate-300 border-slate-800 hover:bg-slate-800'
            }`}
          >
            <span>Port</span>
            {renderSortIcon('port')}
          </button>
        </div>
      </div>

      {/* Main table */}
      <div className="rounded-xl bg-[#1B2336] border border-slate-800 overflow-hidden shadow-xl">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-slate-800 bg-slate-900/70 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                <th className="py-3 px-4 w-28" aria-sort={getAriaSort('port')}>
                  <button
                    type="button"
                    onClick={() => toggleSort('port')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 transition-colors uppercase tracking-wider"
                  >
                    <span>Port</span>
                    {renderSortIcon('port')}
                  </button>
                </th>
                <th className="py-3 px-4 min-w-[210px]" aria-sort={getAriaSort('projectName')}>
                  <button
                    type="button"
                    onClick={() => toggleSort('projectName')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 transition-colors uppercase tracking-wider"
                  >
                    <span>Dự án &amp; Công nghệ</span>
                    {renderSortIcon('projectName')}
                  </button>
                </th>
                <th className="py-3 px-4 min-w-[320px]" aria-sort={getAriaSort('workingDir')}>
                  <button
                    type="button"
                    onClick={() => toggleSort('workingDir')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 transition-colors uppercase tracking-wider"
                  >
                    <span>Thư mục Dự án (Working Dir)</span>
                    {renderSortIcon('workingDir')}
                  </button>
                </th>
                <th className="py-3 px-4 w-36" aria-sort={getAriaSort('memoryBytes')}>
                  <button
                    type="button"
                    onClick={() => toggleSort('memoryBytes')}
                    className="cursor-pointer inline-flex items-center gap-1 hover:text-slate-100 transition-colors uppercase tracking-wider"
                  >
                    <span>Tiến trình</span>
                    {renderSortIcon('memoryBytes')}
                  </button>
                </th>
                <th className="py-3 px-4 min-w-[270px]">Cloudflare Public Tunnel</th>
                <th className="py-3 px-4 text-right w-36">Thao tác</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80 text-sm">
              {sorted.length === 0 ? (
                <tr>
                  <td colSpan={6} className="py-12 text-center text-slate-400">
                    Không có port nào khớp với bộ lọc hiện tại.
                  </td>
                </tr>
              ) : (
                sorted.map((entry) => {
                  const hasQuick = entry.tunnels.some((t) => t.kind === 'quick');
                  const isBusy = busyPort === entry.port;
                  const uptime = formatUptime(entry.startedAt);

                  return (
                    <tr
                      key={entry.key}
                      className={`transition-colors ${
                        entry.hasConflict
                          ? 'bg-red-950/20 hover:bg-red-950/30'
                          : 'hover:bg-slate-800/45'
                      }`}
                    >
                      {/* PORT */}
                      <td className="py-3 px-4 align-top">
                        <div className="flex flex-col items-start gap-1">
                          <a
                            href={`http://localhost:${entry.port}`}
                            target="_blank"
                            rel="noreferrer"
                            title={`Mở http://localhost:${entry.port}`}
                            className="cursor-pointer inline-flex items-center gap-1 font-mono text-sm font-bold px-2.5 py-1 rounded-lg bg-slate-950 text-sky-300 border border-slate-700 hover:border-sky-400 transition-colors"
                          >
                            <span>:{entry.port}</span>
                            <ExternalLink className="w-3 h-3 opacity-70" aria-hidden="true" />
                          </a>
                          <span className="text-[11px] font-mono text-slate-400">
                            {entry.addresses.join(', ')}
                          </span>
                          {entry.hasConflict && (
                            <span
                              title={`Trùng port với: ${entry.conflictPeers
                                ?.map((c) => `${c.projectName} (PID ${c.pid})`)
                                .join(', ')}`}
                              className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-semibold bg-red-500/20 text-red-300 border border-red-500/40"
                            >
                              <AlertTriangle className="w-3 h-3" aria-hidden="true" />
                              TRÙNG PORT
                            </span>
                          )}
                        </div>
                      </td>

                      {/* PROJECT & STACK */}
                      <td className="py-3 px-4 align-top">
                        <div className="flex flex-col items-start gap-1.5">
                          <div className="flex items-center gap-1.5 flex-wrap">
                            <span className="font-semibold text-slate-100 leading-snug">
                              {entry.projectName}
                            </span>
                            {entry.savedProjectId && (
                              <span
                                title="Đã lưu trong danh sách Saved Projects"
                                className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-medium bg-orange-500/15 text-orange-300 border border-orange-500/30"
                              >
                                <BookmarkCheck className="w-3 h-3" aria-hidden="true" />
                                Đã ghim
                              </span>
                            )}
                          </div>
                          <span
                            className={`inline-flex items-center px-2 py-0.5 rounded-md text-[11px] font-medium border ${stackBadgeClass(
                              entry.stack,
                              entry.category
                            )}`}
                          >
                            {entry.stack}
                          </span>
                        </div>
                      </td>

                      {/* WORKING DIRECTORY */}
                      <td className="py-3 px-4 align-top">
                        {entry.workingDir ? (
                          <div className="space-y-1.5">
                            <div
                              className="font-mono text-xs text-slate-200 break-all bg-slate-950/70 px-2.5 py-1.5 rounded-lg border border-slate-800"
                              title={entry.workingDir}
                            >
                              {entry.workingDir}
                            </div>
                            <div className="flex flex-wrap items-center gap-1.5">
                              <button
                                type="button"
                                onClick={() => copyText(`dir-${entry.key}`, entry.workingDir)}
                                className="cursor-pointer inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700 transition-colors"
                              >
                                {copiedKey === `dir-${entry.key}` ? (
                                  <Check className="w-3 h-3 text-emerald-400" aria-hidden="true" />
                                ) : (
                                  <Copy className="w-3 h-3" aria-hidden="true" />
                                )}
                                <span>Copy</span>
                              </button>

                              <button
                                type="button"
                                onClick={() => onOpenOS('explorer', entry.workingDir)}
                                className="cursor-pointer inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700 transition-colors"
                              >
                                <FolderOpen className="w-3 h-3 text-amber-400" aria-hidden="true" />
                                <span>Explorer</span>
                              </button>

                              <button
                                type="button"
                                onClick={() => onOpenOS('vscode', entry.workingDir)}
                                className="cursor-pointer inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700 transition-colors"
                              >
                                <Code2 className="w-3 h-3 text-sky-400" aria-hidden="true" />
                                <span>VS Code</span>
                              </button>

                              <button
                                type="button"
                                onClick={() => onOpenOS('terminal', entry.workingDir)}
                                className="cursor-pointer inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-medium bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700 transition-colors"
                              >
                                <Terminal className="w-3 h-3 text-emerald-400" aria-hidden="true" />
                                <span>Terminal</span>
                              </button>
                            </div>
                          </div>
                        ) : (
                          <span className="text-xs text-slate-500 italic">
                            Tiến trình hệ thống / bảo vệ (không có CWD)
                          </span>
                        )}
                      </td>

                      {/* PROCESS INFO */}
                      <td className="py-3 px-4 align-top">
                        <div className="space-y-0.5 text-xs">
                          <div className="font-mono text-slate-200 font-medium">
                            PID {entry.pid}
                          </div>
                          <div className="text-slate-400">{entry.processName}</div>
                          <div className="text-slate-400 font-mono text-[11px]">
                            {formatMemory(entry.memoryBytes)}
                            {uptime ? ` · ${uptime}` : ''}
                          </div>
                          {entry.commandLine && (
                            <div
                              title={entry.commandLine}
                              className="text-[11px] font-mono text-slate-500 truncate max-w-[150px] pt-0.5"
                            >
                              {entry.commandLine}
                            </div>
                          )}
                        </div>
                      </td>

                      {/* PUBLIC TUNNELS */}
                      <td className="py-3 px-4 align-top">
                        <div className="space-y-2">
                          {entry.tunnels.map((t) => (
                            <div
                              key={t.id}
                              className={`p-2 rounded-lg border text-xs ${
                                t.kind === 'zerotrust'
                                  ? 'bg-emerald-950/30 border-emerald-500/30'
                                  : 'bg-orange-950/30 border-orange-500/30'
                              }`}
                            >
                              <div className="flex items-center justify-between gap-1.5">
                                <span
                                  className={`text-[10px] font-semibold uppercase tracking-wide ${
                                    t.kind === 'zerotrust' ? 'text-emerald-400' : 'text-orange-400'
                                  }`}
                                >
                                  {t.kind === 'zerotrust' ? 'Zero Trust Domain' : 'Quick Tunnel'}
                                  {t.path ? ` (${t.path})` : ''}
                                </span>
                                {t.kind === 'quick' && (
                                  <button
                                    type="button"
                                    disabled={isBusy}
                                    onClick={() => onStopQuickTunnel(entry.port)}
                                    title="Tắt Quick Tunnel này"
                                    aria-label={`Tắt Quick Tunnel cho port ${entry.port}`}
                                    className="cursor-pointer text-red-400 hover:text-red-300 disabled:opacity-50"
                                  >
                                    <XCircle className="w-3.5 h-3.5" aria-hidden="true" />
                                  </button>
                                )}
                              </div>

                              {t.publicUrl ? (
                                <div className="mt-1 flex items-center justify-between gap-1.5">
                                  <a
                                    href={t.publicUrl}
                                    target="_blank"
                                    rel="noreferrer"
                                    className="cursor-pointer font-mono text-xs text-slate-100 hover:text-orange-300 underline decoration-slate-600 truncate"
                                  >
                                    {t.publicUrl.replace(/^https?:\/\//, '')}
                                  </a>
                                  <div className="flex items-center gap-1 shrink-0">
                                    <button
                                      type="button"
                                      onClick={() => copyText(`tun-${t.id}`, t.publicUrl)}
                                      title="Copy Public URL"
                                      aria-label="Copy Public URL"
                                      className="cursor-pointer p-1 rounded bg-slate-900/80 hover:bg-slate-800 text-slate-300"
                                    >
                                      {copiedKey === `tun-${t.id}` ? (
                                        <Check className="w-3.5 h-3.5 text-emerald-400" />
                                      ) : (
                                        <Copy className="w-3.5 h-3.5" />
                                      )}
                                    </button>
                                    <button
                                      type="button"
                                      onClick={() =>
                                        onShowQR(t.publicUrl, `${entry.projectName} (:${entry.port})`)
                                      }
                                      title="Hiển thị mã QR"
                                      aria-label="Hiển thị mã QR"
                                      className="cursor-pointer p-1 rounded bg-slate-900/80 hover:bg-slate-800 text-slate-300"
                                    >
                                      <QrCode className="w-3.5 h-3.5" />
                                    </button>
                                  </div>
                                </div>
                              ) : (
                                <div className="mt-1 text-amber-300 text-xs flex items-center gap-1.5">
                                  <Loader2 className="w-3 h-3 animate-spin" />
                                  <span>Đang cấp phát link...</span>
                                </div>
                              )}
                            </div>
                          ))}

                          {entry.category !== 'tunnel' && (
                            <div className="flex flex-wrap items-center gap-1.5">
                              {!hasQuick && (
                                <button
                                  type="button"
                                  disabled={isBusy}
                                  onClick={() => onStartQuickTunnel(entry.port)}
                                  className="cursor-pointer inline-flex items-center gap-1 px-2.5 py-1 rounded-lg text-xs font-medium bg-orange-500/15 hover:bg-orange-500/25 text-orange-300 border border-orange-500/30 transition-colors disabled:opacity-50"
                                >
                                  {isBusy ? (
                                    <Loader2 className="w-3.5 h-3.5 animate-spin" aria-hidden="true" />
                                  ) : (
                                    <Globe className="w-3.5 h-3.5" aria-hidden="true" />
                                  )}
                                  <span>+ Quick Tunnel</span>
                                </button>
                              )}

                              <button
                                type="button"
                                onClick={() => onAssignDomain(entry)}
                                className="cursor-pointer inline-flex items-center gap-1 px-2.5 py-1 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-300 border border-slate-700 transition-colors"
                              >
                                <Link2 className="w-3.5 h-3.5 text-emerald-400" aria-hidden="true" />
                                <span>+ Domain</span>
                              </button>
                            </div>
                          )}
                        </div>
                      </td>

                      {/* ROW ACTIONS */}
                      <td className="py-3 px-4 align-top text-right">
                        <div className="inline-flex items-center justify-end gap-1.5">
                          {entry.workingDir && (
                            <button
                              type="button"
                              onClick={() => onPinProject(entry)}
                              title="Lưu vào danh sách Dự án để bật/tắt nhanh"
                              aria-label={`Lưu dự án ${entry.projectName}`}
                              className="cursor-pointer p-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 transition-colors"
                            >
                              <BookmarkPlus className="w-4 h-4 text-orange-400" aria-hidden="true" />
                            </button>
                          )}

                          {entry.pid > 4 && (
                            <>
                              <button
                                type="button"
                                onClick={() => onEradicateProject(entry)}
                                title="Quét & Triệt tiêu tận gốc (Diệt cả Watchdog cha, Task Scheduler & Windows Startup để không tự chạy lại)"
                                aria-label={`Triệt tiêu tận gốc dự án trên port ${entry.port}`}
                                className="cursor-pointer p-2 rounded-lg bg-amber-500/15 hover:bg-red-500/25 text-amber-300 hover:text-red-300 border border-amber-500/30 transition-colors"
                              >
                                <ShieldOff className="w-4 h-4" aria-hidden="true" />
                              </button>

                              <button
                                type="button"
                                onClick={() => onKillPort(entry)}
                                title={`Dừng tạm thời tiến trình PID ${entry.pid} trên port ${entry.port}`}
                                aria-label={`Dừng port ${entry.port} PID ${entry.pid}`}
                                className="cursor-pointer p-2 rounded-lg bg-red-500/10 hover:bg-red-500/25 text-red-400 border border-red-500/30 transition-colors"
                              >
                                <Power className="w-4 h-4" aria-hidden="true" />
                              </button>
                            </>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
};
