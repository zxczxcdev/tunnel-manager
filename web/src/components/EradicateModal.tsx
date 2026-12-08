import React, { useEffect, useState } from 'react';
import {
  AlertOctagon,
  CheckCircle2,
  Clock,
  Cpu,
  FileCode2,
  KeySquare,
  Loader2,
  ShieldAlert,
  ShieldOff,
  X,
  XCircle,
} from 'lucide-react';
import { api } from '../api/client';
import type { EradicateActionResult, MechanismKind, PersistenceItem, PortEntry, TargetQuery } from '../types';

interface EradicateModalProps {
  entry: PortEntry | null;
  onClose: () => void;
  onCompleted: () => void;
}

export function kindBadge(kind: MechanismKind): { label: string; cls: string } {
  switch (kind) {
    case 'scheduled_task':
      return {
        label: 'Scheduled Task',
        cls: 'bg-purple-500/15 text-purple-300 border-purple-500/30',
      };
    case 'startup_file':
      return {
        label: 'Windows Startup',
        cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
      };
    case 'registry_run':
      return {
        label: 'Registry Run',
        cls: 'bg-pink-500/15 text-pink-300 border-pink-500/30',
      };
    case 'watchdog_process':
      return {
        label: 'Parent Watchdog',
        cls: 'bg-orange-500/15 text-orange-300 border-orange-500/30',
      };
    case 'target_process':
    default:
      return {
        label: 'Tiến trình giữ Port',
        cls: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
      };
  }
}

export function KindIcon({ kind }: { kind: MechanismKind }) {
  switch (kind) {
    case 'scheduled_task':
      return <Clock className="w-4 h-4 text-purple-400 shrink-0" aria-hidden="true" />;
    case 'startup_file':
      return <FileCode2 className="w-4 h-4 text-amber-400 shrink-0" aria-hidden="true" />;
    case 'registry_run':
      return <KeySquare className="w-4 h-4 text-pink-400 shrink-0" aria-hidden="true" />;
    default:
      return <Cpu className="w-4 h-4 text-orange-400 shrink-0" aria-hidden="true" />;
  }
}

export const EradicateModal: React.FC<EradicateModalProps> = ({ entry, onClose, onCompleted }) => {
  const [loading, setLoading] = useState(false);
  const [executing, setExecuting] = useState(false);
  const [items, setItems] = useState<PersistenceItem[]>([]);
  const [selectedIds, setSelectedIds] = useState<Record<string, boolean>>({});
  const [removeSaved, setRemoveSaved] = useState(true);
  const [results, setResults] = useState<EradicateActionResult[] | null>(null);
  const [error, setError] = useState('');
  const [queryObj, setQueryObj] = useState<TargetQuery | null>(null);

  useEffect(() => {
    if (!entry) return;
    const tq: TargetQuery = {
      port: entry.port,
      pid: entry.pid,
      workingDir: entry.workingDir,
      projectRoot: entry.projectRoot,
      projectName: entry.projectName,
      hostnames: entry.tunnels.map((t) => t.hostname).filter(Boolean),
    };
    setQueryObj(tq);
    setResults(null);
    setError('');
    setLoading(true);

    api
      .scanTargetPersistence(tq)
      .then((res) => {
        setItems(res.items);
        const initSel: Record<string, boolean> = {};
        res.items.forEach((it) => {
          initSel[it.id] = true;
        });
        setSelectedIds(initSel);
      })
      .catch((err) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setLoading(false));
  }, [entry]);

  if (!entry) return null;

  const selectedCount = items.filter((it) => selectedIds[it.id]).length;
  const adminRetryIds = results
    ? results.filter((r) => !r.success && r.needsAdmin).map((r) => r.id)
    : [];

  const handleExecute = async (elevate = false, customIds?: string[]) => {
    const ids = customIds ?? items.filter((it) => selectedIds[it.id]).map((it) => it.id);
    if (ids.length === 0 && !(entry.savedProjectId && removeSaved)) return;

    setExecuting(true);
    setError('');
    try {
      const res = await api.executeEradicate({
        ids,
        target: queryObj ?? undefined,
        removeSavedProjectId:
          !elevate && entry.savedProjectId && removeSaved ? entry.savedProjectId : undefined,
        elevate,
      });
      if (elevate && results) {
        const updatedMap = new Map(res.results.map((r) => [r.id, r]));
        setResults(results.map((old) => updatedMap.get(old.id) ?? old));
      } else {
        setResults(res.results);
      }
      onCompleted();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setExecuting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/85 backdrop-blur-xs flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-label={`Quét & Triệt tiêu tận gốc dự án ${entry.projectName}`}
    >
      <div className="w-full max-w-2xl rounded-2xl bg-[#1B2336] border border-slate-700 shadow-2xl overflow-hidden max-h-[92vh] flex flex-col">
        <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between bg-red-950/30">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="p-2 rounded-lg bg-red-500/20 text-red-400 border border-red-500/30">
              <ShieldOff className="w-5 h-5" aria-hidden="true" />
            </div>
            <div className="min-w-0">
              <h2 className="text-base font-bold text-slate-100 truncate">
                Quét &amp; Triệt Tiêu Tận Gốc — {entry.projectName} (:{entry.port})
              </h2>
              <p className="text-xs text-slate-400 font-mono truncate">{entry.workingDir}</p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Đóng"
            className="cursor-pointer p-1.5 rounded-lg hover:bg-slate-800 text-slate-400 hover:text-slate-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-5 overflow-y-auto space-y-4 text-sm flex-1">
          {loading ? (
            <div className="py-12 flex flex-col items-center justify-center gap-2.5 text-slate-300">
              <Loader2 className="w-6 h-6 animate-spin text-orange-400" />
              <span>
                Đang dò ngược cây tiến trình cha (Watchdog), Task Scheduler, Windows Startup &amp; Registry...
              </span>
            </div>
          ) : results ? (
            <div className="space-y-3">
              <div className="rounded-xl bg-emerald-950/30 border border-emerald-500/30 p-3.5 text-xs text-emerald-200">
                Đã hoàn tất quy trình triệt tiêu theo thứ tự chống hồi sinh (Task Scheduler &rarr; Startup Backup &rarr; Registry &rarr; Watchdog Cha &rarr; Tiến trình Port).
              </div>
              <div className="space-y-2">
                {results.map((r) => (
                  <div
                    key={r.id}
                    className={`p-3 rounded-xl border text-xs flex items-start gap-2.5 ${
                      r.success
                        ? 'bg-slate-900/80 border-slate-800 text-slate-200'
                        : 'bg-red-950/40 border-red-500/40 text-red-200'
                    }`}
                  >
                    {r.success ? (
                      <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0 mt-0.5" />
                    ) : (
                      <XCircle className="w-4 h-4 text-red-400 shrink-0 mt-0.5" />
                    )}
                    <div className="min-w-0">
                      <div className="font-semibold">{r.name}</div>
                      <div className="text-slate-400 break-all mt-0.5">{r.message}</div>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ) : (
            <>
              <div className="rounded-xl bg-amber-950/25 border border-amber-500/30 p-3 text-xs text-amber-200 flex items-start gap-2.5">
                <AlertOctagon className="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
                <div>
                  Tìm thấy <b>{items.length} mắt xích</b> liên quan đến dự án này. Các file trong
                  Windows Startup sẽ không bị xóa mất mà được chuyển an toàn vào thư mục cách ly{' '}
                  <code className="text-amber-100">~/.tunnel-manager/quarantine/</code>.
                </div>
              </div>

              {error && (
                <div className="rounded-lg bg-red-950/40 border border-red-500/40 px-3 py-2 text-xs text-red-300">
                  {error}
                </div>
              )}

              <div className="space-y-2.5">
                {items.map((it) => {
                  const badge = kindBadge(it.kind);
                  return (
                    <label
                      key={it.id}
                      className="cursor-pointer block p-3.5 rounded-xl bg-slate-900/80 border border-slate-800 hover:border-slate-700 transition-colors"
                    >
                      <div className="flex items-start gap-3">
                        <input
                          type="checkbox"
                          checked={!!selectedIds[it.id]}
                          onChange={(e) =>
                            setSelectedIds({ ...selectedIds, [it.id]: e.target.checked })
                          }
                          className="mt-1 w-4 h-4 accent-red-500 cursor-pointer"
                        />
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex items-center justify-between gap-2 flex-wrap">
                            <div className="flex items-center gap-2">
                              <KindIcon kind={it.kind} />
                              <span className="font-semibold text-slate-100 text-xs sm:text-sm">
                                {it.name}
                              </span>
                            </div>
                            <span
                              className={`px-2 py-0.5 rounded text-[10px] font-semibold border ${badge.cls}`}
                            >
                              {badge.label}
                            </span>
                          </div>

                          <div className="font-mono text-[11px] text-slate-300 bg-slate-950/90 px-2.5 py-1.5 rounded border border-slate-800/90 break-all">
                            {it.command}
                          </div>

                          {it.detail && (
                            <div className="text-[11px] text-slate-400 break-all">{it.detail}</div>
                          )}

                          <div className="flex items-center justify-between gap-2 pt-0.5 text-[11px]">
                            <span className="text-slate-400">{it.matchReason}</span>
                            <span className="text-orange-300 font-medium">
                              &rarr; {it.actionLabel}
                            </span>
                          </div>
                        </div>
                      </div>
                    </label>
                  );
                })}

                {entry.savedProjectId && (
                  <label className="cursor-pointer flex items-center gap-3 p-3 rounded-xl bg-slate-900/60 border border-slate-800 text-xs text-slate-200">
                    <input
                      type="checkbox"
                      checked={removeSaved}
                      onChange={(e) => setRemoveSaved(e.target.checked)}
                      className="w-4 h-4 accent-red-500 cursor-pointer"
                    />
                    <span>Đồng thời gỡ bỏ dự án này khỏi danh sách Dự Án Đã Lưu của Tunnel Manager</span>
                  </label>
                )}
              </div>
            </>
          )}
        </div>

        <div className="px-5 py-3.5 border-t border-slate-800 bg-slate-900/70 flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer px-4 py-2 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200"
          >
            {results ? 'Đóng' : 'Hủy'}
          </button>
          {results && adminRetryIds.length > 0 && (
            <button
              type="button"
              disabled={executing}
              onClick={() => handleExecute(true, adminRetryIds)}
              className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-xs font-semibold bg-amber-500 hover:bg-amber-400 text-slate-950 disabled:opacity-50"
            >
              {executing ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin" />
              ) : (
                <ShieldAlert className="w-3.5 h-3.5" />
              )}
              <span>Cấp quyền Administrator (UAC) cho {adminRetryIds.length} mục</span>
            </button>
          )}
          {!results && !loading && (
            <button
              type="button"
              disabled={executing || (selectedCount === 0 && !(entry.savedProjectId && removeSaved))}
              onClick={() => handleExecute(false)}
              className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-xs font-semibold bg-red-500 hover:bg-red-400 text-slate-950 disabled:opacity-50"
            >
              {executing ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin" />
              ) : (
                <ShieldOff className="w-3.5 h-3.5" />
              )}
              <span>Dừng &amp; Vô Hiệu Hóa Vĩnh Viễn ({selectedCount} mục)</span>
            </button>
          )}
        </div>
      </div>
    </div>
  );
};
