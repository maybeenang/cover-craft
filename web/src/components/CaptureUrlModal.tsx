import { useEffect, useState } from 'react';
import { Globe, Loader2, X } from 'lucide-react';
import type { AssetInfo, CaptureOptions } from '../types/scene';
import { ApiError, captureUrl } from '../api/client';

export interface CaptureUrlModalProps {
  open: boolean;
  selectedSlotId: string | null;
  onClose: () => void;
  onCaptured: (asset: AssetInfo, targetSlotId?: string) => void;
}

export function CaptureUrlModal({
  open,
  selectedSlotId,
  onClose,
  onCaptured,
}: CaptureUrlModalProps) {
  const [url, setUrl] = useState('');
  const [viewport, setViewport] = useState<'desktop' | 'laptop' | 'mobile'>('desktop');
  const [fullPage, setFullPage] = useState(false);
  const [darkMode, setDarkMode] = useState(false);
  const [waitMs, setWaitMs] = useState(300);
  const [assignToSelected, setAssignToSelected] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) {
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, submitting, onClose]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = url.trim();
    if (!trimmed) {
      setError('Please enter a valid http:// or https:// URL.');
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const opts: CaptureOptions = {
        url: trimmed,
        viewport,
        fullPage,
        darkMode,
        waitMs: Number.isFinite(waitMs) ? Math.max(0, waitMs) : 0,
      };
      const asset = await captureUrl(opts);
      onCaptured(asset, assignToSelected && selectedSlotId ? selectedSlotId : undefined);
      setUrl('');
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.status === 503) {
        setError(
          `${err.message}. Start Docker Compose with "--profile browser" or configure CHROME_WS_URL to enable live URL capture.`,
        );
      } else {
        setError(err instanceof Error ? err.message : 'Failed to capture URL screenshot.');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/30 backdrop-blur-[2px] p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="capture-modal-title"
        className="w-full max-w-[460px] rounded-[10px] bg-[var(--surface-top)] shadow-[var(--shadow-modal)] overflow-hidden"
      >
        <div className="px-5 py-4 border-b border-[var(--ink-6)] flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Globe className="w-4 h-4 text-[var(--ink-11)]" strokeWidth={1.75} />
            <h2 id="capture-modal-title" className="text-[15px] font-medium text-[var(--ink-12)]">
              Capture Live Webpage
            </h2>
          </div>
          <button
            type="button"
            aria-label="Close capture modal"
            onClick={onClose}
            disabled={submitting}
            className="w-7 h-7 rounded-[6px] inline-flex items-center justify-center text-[var(--ink-10)] hover:bg-[var(--ink-3)] hover:text-[var(--ink-12)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="p-5 space-y-4">
          <div className="space-y-1.5">
            <label htmlFor="capture-url-input" className="block text-[12px] font-medium text-[var(--ink-11)]">
              Target URL
            </label>
            <input
              id="capture-url-input"
              type="url"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://example.com"
              autoFocus
              required
              className="tactile-well w-full h-9 px-3 rounded-[6px] text-[13px] placeholder:text-[var(--ink-9)]"
            />
          </div>

          <div className="space-y-1.5">
            <span className="block text-[12px] font-medium text-[var(--ink-11)]">Viewport</span>
            <div className="grid grid-cols-3 gap-1.5">
              {(
                [
                  { id: 'desktop', label: 'Desktop', meta: '1440×900' },
                  { id: 'laptop', label: 'Laptop', meta: '1280×800' },
                  { id: 'mobile', label: 'Mobile', meta: '390×844' },
                ] as const
              ).map((vp) => {
                const active = viewport === vp.id;
                return (
                  <button
                    key={vp.id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setViewport(vp.id)}
                    className={`p-2 rounded-[6px] text-left cursor-pointer transition-colors ${
                      active
                        ? 'bg-[var(--ink-12)] text-[var(--ink-1)]'
                        : 'bg-[var(--ink-3)] text-[var(--ink-12)] hover:bg-[var(--ink-4)]'
                    }`}
                  >
                    <div className="text-[12px] font-medium">{vp.label}</div>
                    <div className={`text-[10.5px] font-mono ${active ? 'text-[var(--ink-7)]' : 'text-[var(--ink-10)]'}`}>
                      {vp.meta}
                    </div>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3 pt-1">
            <label className="flex items-center gap-2 text-[12.5px] text-[var(--ink-12)] cursor-pointer">
              <input
                type="checkbox"
                checked={fullPage}
                onChange={(e) => setFullPage(e.target.checked)}
                className="rounded border-[var(--ink-7)] accent-[var(--ink-12)]"
              />
              Full scrollable page
            </label>
            <label className="flex items-center gap-2 text-[12.5px] text-[var(--ink-12)] cursor-pointer">
              <input
                type="checkbox"
                checked={darkMode}
                onChange={(e) => setDarkMode(e.target.checked)}
                className="rounded border-[var(--ink-7)] accent-[var(--ink-12)]"
              />
              Prefer dark mode
            </label>
          </div>

          <div className="flex items-center justify-between gap-3">
            <label htmlFor="capture-wait-ms" className="text-[12px] font-medium text-[var(--ink-11)]">
              Extra settle wait (ms)
            </label>
            <input
              id="capture-wait-ms"
              type="number"
              min={0}
              max={30000}
              step={100}
              value={waitMs}
              onChange={(e) => setWaitMs(Number(e.target.value))}
              className="tactile-well w-24 h-8 px-2.5 rounded-[6px] text-[12.5px] font-mono text-right"
            />
          </div>

          {selectedSlotId && (
            <label className="flex items-center gap-2 text-[12.5px] text-[var(--ink-11)] cursor-pointer">
              <input
                type="checkbox"
                checked={assignToSelected}
                onChange={(e) => setAssignToSelected(e.target.checked)}
                className="rounded border-[var(--ink-7)] accent-[var(--ink-12)]"
              />
              Assign directly to <span className="font-mono text-[var(--ink-12)]">{selectedSlotId}</span>
            </label>
          )}

          {error && (
            <div
              role="alert"
              className="p-3 rounded-[7px] bg-red-50 border border-red-200 text-red-800 text-[12px] leading-relaxed"
            >
              {error}
            </div>
          )}

          <div className="pt-2 flex items-center justify-end gap-2">
            <button
              type="button"
              onClick={onClose}
              disabled={submitting}
              className="tactile-btn h-9 px-3.5 rounded-[6px] text-[13px] font-medium cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="tactile-primary h-9 px-4 rounded-[6px] text-[13px] font-medium inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-60"
            >
              {submitting && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {submitting ? 'Capturing…' : 'Capture Screenshot'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
