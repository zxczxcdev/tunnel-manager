import React, { useEffect, useRef, useState } from 'react';
import { ScrollText, X } from 'lucide-react';
import type { LogLine } from '../types';

interface LogDrawerProps {
  streamId: string | null;
  title: string;
  onClose: () => void;
}

export const LogDrawer: React.FC<LogDrawerProps> = ({ streamId, title, onClose }) => {
  const [lines, setLines] = useState<LogLine[]>([]);
  const bottomRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!streamId) {
      setLines([]);
      return;
    }
    setLines([]);
    const es = new EventSource(`/api/logs?stream=${encodeURIComponent(streamId)}&sse=1`);
    es.onmessage = (ev) => {
      try {
        const line = JSON.parse(ev.data) as LogLine;
        setLines((prev) => {
          const next = [...prev, line];
          return next.length > 500 ? next.slice(next.length - 500) : next;
        });
      } catch {
        // ignore malformed frame
      }
    };
    return () => es.close();
  }, [streamId]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'auto' });
  }, [lines]);

  if (!streamId) return null;

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/75 backdrop-blur-xs flex justify-end"
      role="dialog"
      aria-modal="true"
      aria-label={`Console Log: ${title}`}
    >
      <div className="w-full max-w-2xl bg-slate-950 border-l border-slate-800 h-full flex flex-col shadow-2xl">
        <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between bg-slate-900">
          <div className="flex items-center gap-2 min-w-0">
            <ScrollText className="w-4 h-4 text-orange-400 shrink-0" aria-hidden="true" />
            <h3 className="font-semibold text-sm text-slate-100 truncate">
              Realtime Log — {title}
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Đóng cửa sổ log"
            className="cursor-pointer p-1.5 rounded-lg hover:bg-slate-800 text-slate-400 hover:text-slate-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 font-mono text-xs space-y-1 bg-slate-950">
          {lines.length === 0 ? (
            <div className="text-slate-500 italic">
              Chưa có dữ liệu log trong phiên này (tiến trình chạy từ ngoài IDE không phát stdout vào daemon).
            </div>
          ) : (
            lines.map((l, idx) => (
              <div key={idx} className="leading-relaxed break-all">
                <span className="text-slate-500 select-none mr-2">[{l.ts}]</span>
                <span className="text-slate-200">{l.text}</span>
              </div>
            ))
          )}
          <div ref={bottomRef} />
        </div>
      </div>
    </div>
  );
};
