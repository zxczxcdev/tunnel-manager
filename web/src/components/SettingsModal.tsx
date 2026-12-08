import React, { useEffect, useState } from 'react';
import { Bell, CheckCircle2, KeyRound, Loader2, Send, ShieldCheck, X } from 'lucide-react';
import { api } from '../api/client';
import type { DiscoverySummary, SafeSettingsView } from '../types';

interface SettingsModalProps {
  open: boolean;
  settings: SafeSettingsView;
  onClose: () => void;
  onSaved: () => void;
}

type SettingsTab = 'telegram' | 'cloudflare';

export const SettingsModal: React.FC<SettingsModalProps> = ({
  open,
  settings,
  onClose,
  onSaved,
}) => {
  const [tab, setTab] = useState<SettingsTab>('telegram');

  // Cloudflare & System state
  const [apiToken, setApiToken] = useState('');
  const [accountId, setAccountId] = useState(settings.accountId ?? '');
  const [accountName, setAccountName] = useState(settings.accountName ?? '');
  const [tunnelId, setTunnelId] = useState(settings.tunnelId ?? '');
  const [tunnelName, setTunnelName] = useState(settings.tunnelName ?? '');
  const [defaultZone, setDefaultZone] = useState(settings.defaultZone ?? '');
  const [autostart, setAutostart] = useState(settings.autostartEnabled);

  // Telegram Bot state
  const [tgEnabled, setTgEnabled] = useState(settings.telegram?.enabled ?? false);
  const [tgBotToken, setTgBotToken] = useState('');
  const [tgChatId, setTgChatId] = useState(settings.telegram?.chatId ?? '');
  const [tgConflict, setTgConflict] = useState(settings.telegram?.alertOnPortConflict ?? true);
  const [tgOffline, setTgOffline] = useState(settings.telegram?.alertOnOfflineOrigin ?? true);
  const [tgRecovery, setTgRecovery] = useState(settings.telegram?.alertOnRecovery ?? true);

  const [discovery, setDiscovery] = useState<DiscoverySummary | null>(null);
  const [testing, setTesting] = useState(false);
  const [testingTg, setTestingTg] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [message, setMessage] = useState('');

  useEffect(() => {
    if (open) {
      setAccountId(settings.accountId ?? '');
      setAccountName(settings.accountName ?? '');
      setTunnelId(settings.tunnelId ?? '');
      setTunnelName(settings.tunnelName ?? '');
      setDefaultZone(settings.defaultZone ?? '');
      setAutostart(settings.autostartEnabled);

      setTgEnabled(settings.telegram?.enabled ?? false);
      setTgChatId(settings.telegram?.chatId ?? '');
      setTgConflict(settings.telegram?.alertOnPortConflict ?? true);
      setTgOffline(settings.telegram?.alertOnOfflineOrigin ?? true);
      setTgRecovery(settings.telegram?.alertOnRecovery ?? true);
      setError('');
      setMessage('');
    }
  }, [open, settings]);

  if (!open) return null;

  const handleDiscover = async () => {
    setTesting(true);
    setError('');
    setMessage('');
    try {
      const res = await api.discoverZeroTrust(apiToken.trim());
      setDiscovery(res);
      if (res.suggestedAccountId) {
        setAccountId(res.suggestedAccountId);
        const acc = res.accounts.find((a) => a.id === res.suggestedAccountId);
        if (acc) setAccountName(acc.name);
      }
      if (res.suggestedTunnelId) {
        setTunnelId(res.suggestedTunnelId);
        const tun = res.tunnels.find((t) => t.id === res.suggestedTunnelId);
        if (tun) setTunnelName(tun.name);
      }
      if (!defaultZone && res.zones.length > 0) {
        setDefaultZone(res.zones[0].name);
      }
      setMessage(
        res.matchedLocalService
          ? 'Đã kết nối và tự động khớp đúng Zero Trust Tunnel đang chạy trên máy!'
          : 'Kết nối Cloudflare API thành công! Hãy kiểm tra Tunnel bên dưới và bấm Lưu.'
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setTesting(false);
    }
  };

  const handleTestTelegram = async () => {
    setTestingTg(true);
    setError('');
    setMessage('');
    try {
      await api.testTelegram({
        botToken: tgBotToken.trim() || undefined,
        chatId: tgChatId.trim() || undefined,
      });
      setMessage('Đã gửi tin nhắn thử tới Bot Telegram thành công! Hãy kiểm tra Telegram của bạn.');
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setTestingTg(false);
    }
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError('');
    try {
      // Save Cloudflare settings
      const cfPayload: {
        apiToken?: string;
        accountId: string;
        accountName: string;
        tunnelId: string;
        tunnelName: string;
        defaultZone: string;
      } = {
        accountId,
        accountName,
        tunnelId,
        tunnelName,
        defaultZone,
      };
      if (apiToken.trim() !== '') {
        cfPayload.apiToken = apiToken.trim();
      }
      await api.saveCloudflareSettings(cfPayload);

      // Save Telegram settings
      const tgPayload: {
        enabled: boolean;
        botToken?: string;
        chatId: string;
        alertOnPortConflict: boolean;
        alertOnOfflineOrigin: boolean;
        alertOnRecovery: boolean;
      } = {
        enabled: tgEnabled,
        chatId: tgChatId.trim(),
        alertOnPortConflict: tgConflict,
        alertOnOfflineOrigin: tgOffline,
        alertOnRecovery: tgRecovery,
      };
      if (tgBotToken.trim() !== '') {
        tgPayload.botToken = tgBotToken.trim();
      }
      await api.saveTelegramSettings(tgPayload);

      if (autostart !== settings.autostartEnabled) {
        await api.setAutostart(autostart);
      }
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-xs flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-label="Cài đặt hệ thống, Telegram Bot & Cloudflare API"
    >
      <div className="w-full max-w-xl rounded-2xl bg-[#1B2336] border border-slate-700 shadow-2xl overflow-hidden max-h-[92vh] flex flex-col">
        <div className="px-5 py-4 border-b border-slate-800 flex items-center justify-between bg-slate-900/70">
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-5 h-5 text-orange-400" aria-hidden="true" />
            <h2 className="text-base font-bold text-slate-100">Cài đặt Hệ thống &amp; Cảnh báo</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Đóng cài đặt"
            className="cursor-pointer p-1.5 rounded-lg hover:bg-slate-800 text-slate-400 hover:text-slate-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Sub-tabs */}
        <div className="px-5 pt-3 border-b border-slate-800 flex gap-2 bg-slate-900/30">
          <button
            type="button"
            onClick={() => {
              setTab('telegram');
              setError('');
              setMessage('');
            }}
            className={`cursor-pointer inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-semibold border-b-2 transition-colors ${
              tab === 'telegram'
                ? 'border-orange-400 text-orange-300'
                : 'border-transparent text-slate-400 hover:text-slate-200'
            }`}
          >
            <Bell className="w-3.5 h-3.5" aria-hidden="true" />
            <span>Bot Telegram (Trùng Port / 502)</span>
          </button>
          <button
            type="button"
            onClick={() => {
              setTab('cloudflare');
              setError('');
              setMessage('');
            }}
            className={`cursor-pointer inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-semibold border-b-2 transition-colors ${
              tab === 'cloudflare'
                ? 'border-orange-400 text-orange-300'
                : 'border-transparent text-slate-400 hover:text-slate-200'
            }`}
          >
            <ShieldCheck className="w-3.5 h-3.5" aria-hidden="true" />
            <span>Cloudflare Zero Trust &amp; Windows</span>
          </button>
        </div>

        <form onSubmit={handleSave} className="p-5 space-y-4 text-sm overflow-y-auto">
          {message && (
            <div className="rounded-lg bg-emerald-950/40 border border-emerald-500/40 px-3 py-2 text-xs text-emerald-300 flex items-center gap-2">
              <CheckCircle2 className="w-4 h-4 shrink-0" />
              <span>{message}</span>
            </div>
          )}

          {error && (
            <div className="rounded-lg bg-red-950/40 border border-red-500/40 px-3 py-2 text-xs text-red-300">
              {error}
            </div>
          )}

          {tab === 'telegram' ? (
            <div className="space-y-4">
              <label className="cursor-pointer flex items-center justify-between p-3.5 rounded-xl bg-slate-900/80 border border-slate-800">
                <div>
                  <div className="text-xs font-semibold text-slate-100">
                    Bật tự động gửi cảnh báo về Telegram
                  </div>
                  <div className="text-[11px] text-slate-400 mt-0.5">
                    Giám sát ngầm 24/7 trong daemon ngay cả khi đã đóng tab trình duyệt
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={tgEnabled}
                  onChange={(e) => setTgEnabled(e.target.checked)}
                  className="w-4 h-4 accent-orange-500 cursor-pointer"
                />
              </label>

              <div className="space-y-1.5">
                <label htmlFor="tg-token" className="block text-xs font-semibold text-slate-300">
                  Telegram Bot Token (từ @BotFather — mã hóa DPAPI)
                </label>
                <div className="relative">
                  <KeyRound
                    className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2"
                    aria-hidden="true"
                  />
                  <input
                    id="tg-token"
                    type="password"
                    value={tgBotToken}
                    onChange={(e) => setTgBotToken(e.target.value)}
                    placeholder={
                      settings.telegram?.hasBotToken
                        ? '•••••••••••••••• (Đã lưu — để trống nếu giữ nguyên)'
                        : 'VD: 123456789:ABCdefGHIjklMNOpqrSTUvwxYZ'
                    }
                    className="w-full pl-9 pr-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100 focus:outline-none focus:ring-2 focus:ring-orange-500"
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <label htmlFor="tg-chat" className="block text-xs font-semibold text-slate-300">
                  Telegram Chat ID (ID cá nhân hoặc Group / Channel)
                </label>
                <div className="flex gap-2">
                  <input
                    id="tg-chat"
                    type="text"
                    value={tgChatId}
                    onChange={(e) => setTgChatId(e.target.value)}
                    placeholder="VD: 987654321 hoặc -1001234567890"
                    className="flex-1 px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100 focus:outline-none focus:ring-2 focus:ring-orange-500"
                  />
                  <button
                    type="button"
                    disabled={
                      testingTg ||
                      !tgChatId.trim() ||
                      (!tgBotToken.trim() && !settings.telegram?.hasBotToken)
                    }
                    onClick={handleTestTelegram}
                    className="cursor-pointer shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-semibold bg-sky-500/20 hover:bg-sky-500/30 text-sky-300 border border-sky-500/30 disabled:opacity-50"
                  >
                    {testingTg ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <Send className="w-3.5 h-3.5" />
                    )}
                    <span>Ping Thử</span>
                  </button>
                </div>
              </div>

              <div className="space-y-2 rounded-xl bg-slate-900/60 border border-slate-800 p-3.5">
                <div className="text-xs font-semibold text-slate-300 mb-1">
                  Sự kiện nhận thông báo
                </div>
                <label className="cursor-pointer flex items-center gap-2.5 text-xs text-slate-200">
                  <input
                    type="checkbox"
                    checked={tgConflict}
                    onChange={(e) => setTgConflict(e.target.checked)}
                    className="w-4 h-4 accent-orange-500 cursor-pointer"
                  />
                  <span>Phát hiện Trùng Port (nhiều tiến trình/dự án cùng mở 1 port)</span>
                </label>
                <label className="cursor-pointer flex items-center gap-2.5 text-xs text-slate-200">
                  <input
                    type="checkbox"
                    checked={tgOffline}
                    onChange={(e) => setTgOffline(e.target.checked)}
                    className="w-4 h-4 accent-orange-500 cursor-pointer"
                  />
                  <span>Phát hiện Lỗi 502 Offline Origin (Tunnel đang mở nhưng Port dự án bị sập/tắt)</span>
                </label>
                <label className="cursor-pointer flex items-center gap-2.5 text-xs text-slate-200">
                  <input
                    type="checkbox"
                    checked={tgRecovery}
                    onChange={(e) => setTgRecovery(e.target.checked)}
                    className="w-4 h-4 accent-orange-500 cursor-pointer"
                  />
                  <span>Thông báo khi sự cố đã được khắc phục (Online trở lại / hết trùng port)</span>
                </label>
              </div>

              {settings.telegram?.lastAlertError && (
                <div className="rounded-lg bg-red-950/30 border border-red-500/30 px-3 py-2 text-[11px] text-red-300">
                  Lỗi gửi gần nhất: {settings.telegram.lastAlertError}
                </div>
              )}
            </div>
          ) : (
            <div className="space-y-4">
              <div className="space-y-1.5">
                <label htmlFor="cf-token" className="block text-xs font-semibold text-slate-300">
                  Cloudflare API Token (Mã hóa bảo mật bằng Windows DPAPI)
                </label>
                <div className="flex gap-2">
                  <div className="relative flex-1">
                    <KeyRound
                      className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2"
                      aria-hidden="true"
                    />
                    <input
                      id="cf-token"
                      type="password"
                      value={apiToken}
                      onChange={(e) => setApiToken(e.target.value)}
                      placeholder={
                        settings.hasApiToken
                          ? '•••••••••••••••• (Đã lưu — để trống nếu giữ nguyên)'
                          : 'Nhập API Token (Cloudflare Tunnel:Edit + DNS:Edit)'
                      }
                      className="w-full pl-9 pr-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100 focus:outline-none focus:ring-2 focus:ring-orange-500"
                    />
                  </div>
                  <button
                    type="button"
                    disabled={testing || (!apiToken.trim() && !settings.hasApiToken)}
                    onClick={handleDiscover}
                    className="cursor-pointer shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-semibold bg-orange-500/20 hover:bg-orange-500/30 text-orange-300 border border-orange-500/30 disabled:opacity-50"
                  >
                    {testing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    <span>Kiểm tra &amp; Tự nhận diện</span>
                  </button>
                </div>
                <p className="text-[11px] text-slate-400">
                  Cần quyền Account &rarr; Cloudflare Tunnel:Edit và Zone &rarr; DNS:Edit để thêm/xóa subdomain tự động.
                </p>
              </div>

              {discovery ? (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">Account</label>
                    <select
                      value={accountId}
                      onChange={(e) => {
                        setAccountId(e.target.value);
                        const found = discovery.accounts.find((a) => a.id === e.target.value);
                        if (found) setAccountName(found.name);
                      }}
                      className="w-full px-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                    >
                      {discovery.accounts.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.name}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      Zero Trust Tunnel
                    </label>
                    <select
                      value={tunnelId}
                      onChange={(e) => {
                        setTunnelId(e.target.value);
                        const found = discovery.tunnels.find((t) => t.id === e.target.value);
                        if (found) setTunnelName(found.name);
                      }}
                      className="w-full px-3 py-2 text-xs rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                    >
                      {discovery.tunnels.map((t) => (
                        <option key={t.id} value={t.id}>
                          {t.name} ({t.status})
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
              ) : (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      Account ID
                    </label>
                    <input
                      type="text"
                      value={accountId}
                      onChange={(e) => setAccountId(e.target.value)}
                      placeholder="Tự điền khi bấm Kiểm tra"
                      className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                    />
                  </div>
                  <div>
                    <label className="block text-xs font-medium text-slate-400 mb-1">
                      Tunnel ID
                    </label>
                    <input
                      type="text"
                      value={tunnelId}
                      onChange={(e) => setTunnelId(e.target.value)}
                      placeholder="Tự điền khi bấm Kiểm tra"
                      className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                    />
                  </div>
                </div>
              )}

              <div>
                <label className="block text-xs font-medium text-slate-400 mb-1">
                  Domain gốc mặc định (VD: example.com)
                </label>
                <input
                  type="text"
                  value={defaultZone}
                  onChange={(e) => setDefaultZone(e.target.value)}
                  placeholder="example.com"
                  className="w-full px-3 py-2 text-xs font-mono rounded-lg bg-slate-950 border border-slate-700 text-slate-100"
                />
              </div>

              <label className="cursor-pointer flex items-center justify-between p-3 rounded-xl bg-slate-900/80 border border-slate-800">
                <div>
                  <div className="text-xs font-semibold text-slate-200">
                    Khởi động Tunnel Manager cùng Windows
                  </div>
                  <div className="text-[11px] text-slate-400">
                    Chạy daemon ngầm tại http://127.0.0.1:{settings.daemonPort} ngay khi đăng nhập
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={autostart}
                  onChange={(e) => setAutostart(e.target.checked)}
                  className="w-4 h-4 accent-orange-500 cursor-pointer"
                />
              </label>
            </div>
          )}

          <div className="pt-2 border-t border-slate-800 flex items-center justify-end gap-2">
            <button
              type="button"
              onClick={onClose}
              className="cursor-pointer px-4 py-2 rounded-lg text-xs font-medium bg-slate-800 hover:bg-slate-700 text-slate-200"
            >
              Hủy
            </button>
            <button
              type="submit"
              disabled={saving}
              className="cursor-pointer inline-flex items-center gap-1.5 px-4 py-2 rounded-lg text-xs font-semibold bg-orange-500 hover:bg-orange-400 text-slate-950 disabled:opacity-50"
            >
              {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              <span>Lưu Cài Đặt</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
