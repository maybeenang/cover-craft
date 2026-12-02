import { type KeyboardEvent, useEffect, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  BookmarkPlus,
  Download,
  Eye,
  EyeOff,
  Globe,
  ImagePlus,
  Loader2,
  Palette,
  Plus,
  RotateCcw,
  Sparkles,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import type {
  BackgroundConfig,
  CanvasPreset,
  FrameConfig,
  OutputFormat,
  OverlayConfig,
  PaletteResult,
  Preset,
  SceneConfig,
  SlotOverride,
  TemplateSummary,
} from '../types/scene';
import {
  CANVAS_PRESETS,
  CURATED_GRADIENTS,
  CURATED_SOLIDS,
  FONT_OPTIONS,
  resolveCanvasDimensions,
  resolveCanvasPreset,
  resolveSceneSlots,
} from '../utils/sceneDefaults';

export type InspectorTab = 'slots' | 'background' | 'frame' | 'text' | 'export';

export interface InspectorPanelProps {
  activeTab: InspectorTab;
  onTabChange: (tab: InspectorTab) => void;
  template: TemplateSummary | null;
  scene: SceneConfig;
  selectedSlotId: string | null;
  onSelectSlot: (slotId: string | null) => void;
  onUpdateScene: (updater: (prev: SceneConfig) => SceneConfig) => void;
  onUploadFiles: (files: File[], targetSlotId?: string) => Promise<void>;
  onUploadBgImage: (file: File) => Promise<void>;
  onUploadLogoImage: (file: File) => Promise<void>;
  uploadError?: string | null;
  onClearUploadError?: () => void;
  onOpenCapture: () => void;
  onMatchPalette: (source: string) => Promise<PaletteResult | null>;
  paletteResult: PaletteResult | null;
  paletteLoading: boolean;
  paletteError: string | null;
  exportFormat: OutputFormat;
  exportQuality: number;
  exporting: boolean;
  exportStatus: string | null;
  onExportFormatChange: (fmt: OutputFormat) => void;
  onExportQualityChange: (q: number) => void;
  onExport: () => Promise<void>;
  presets: Preset[];
  presetError?: string | null;
  onClearPresetError?: () => void;
  onSavePreset: (name: string) => Promise<boolean | void>;
  onLoadPreset: (preset: Preset) => void;
  onDeletePreset: (id: string) => Promise<boolean | void>;
}

function parseDimensionDraft(raw: string): number | null {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) return null;
  const n = Number(trimmed);
  if (!Number.isInteger(n) || n < 64 || n > 8192) return null;
  return n;
}

function useDimensionDraft(
  value: number | undefined,
  fallback: number,
  presetKey: CanvasPreset,
  onCommit: (next: number) => void,
) {
  const committed = value && value > 0 ? value : fallback;
  const [draft, setDraft] = useState<string>(() => String(committed));

  useEffect(() => {
    setDraft((prev) =>
      parseDimensionDraft(prev) === committed ? prev : String(committed),
    );
  }, [committed, presetKey]);

  const onChange = (raw: string) => {
    setDraft(raw);
    const parsed = parseDimensionDraft(raw);
    if (parsed !== null) {
      onCommit(parsed);
    }
  };

  const onBlur = () => {
    const parsed = parseDimensionDraft(draft);
    if (parsed !== null) {
      setDraft(String(parsed));
      onCommit(parsed);
    } else {
      setDraft(String(committed));
    }
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      const parsed = parseDimensionDraft(draft);
      if (parsed !== null) {
        setDraft(String(parsed));
        onCommit(parsed);
      }
    }
  };

  return { draft, onChange, onBlur, onKeyDown };
}

function assetPreviewSrc(source: string): string | null {
  const s = source.trim();
  if (!s) return null;
  if (s.startsWith('asset://')) {
    return `/api/assets/${encodeURIComponent(s.slice('asset://'.length))}`;
  }
  if (s.startsWith('data:image/') || s.startsWith('http://') || s.startsWith('https://') || s.startsWith('/')) {
    return s;
  }
  return null;
}

export function InspectorPanel({
  activeTab,
  onTabChange,
  template,
  scene,
  selectedSlotId,
  onSelectSlot,
  onUpdateScene,
  onUploadFiles,
  onUploadBgImage,
  onUploadLogoImage,
  uploadError = null,
  onClearUploadError,
  onOpenCapture,
  onMatchPalette,
  paletteResult,
  paletteLoading,
  paletteError,
  exportFormat,
  exportQuality,
  exporting,
  exportStatus,
  onExportFormatChange,
  onExportQualityChange,
  onExport,
  presets,
  presetError = null,
  onClearPresetError,
  onSavePreset,
  onLoadPreset,
  onDeletePreset,
}: InspectorPanelProps) {
  const [imageUrlInput, setImageUrlInput] = useState('');
  const [presetName, setPresetName] = useState('');
  const [savingPreset, setSavingPreset] = useState(false);
  const [deletingPresetId, setDeletingPresetId] = useState<string | null>(null);
  const [localUploadError, setLocalUploadError] = useState<string | null>(null);
  const [localPresetError, setLocalPresetError] = useState<string | null>(null);

  const effectiveUploadError = uploadError ?? localUploadError;
  const effectivePresetError = presetError ?? localPresetError;

  const poolUploadRef = useRef<HTMLInputElement | null>(null);
  const bgUploadRef = useRef<HTMLInputElement | null>(null);
  const logoUploadRef = useRef<HTMLInputElement | null>(null);

  const resolvedSlots = template ? resolveSceneSlots(template, scene) : [];
  const activeSlotId = selectedSlotId || '';
  const activeSlotSpec = activeSlotId ? template?.slots.find((s) => s.id === activeSlotId) || null : null;
  const activeSlotOv: SlotOverride = (activeSlotId && scene.slots?.[activeSlotId]) || {};
  const activeResolvedSlot = activeSlotId ? resolvedSlots.find((s) => s.id === activeSlotId) || null : null;

  const bg: BackgroundConfig = scene.background || {};
  const bgType = bg.type || 'solid';
  const frame: FrameConfig = scene.frame || {};
  const overlay: OverlayConfig = scene.overlay || {};
  const effectivePreset = resolveCanvasPreset(scene);
  const dims = resolveCanvasDimensions(scene);

  const commitCustomDimension = (patch: { width?: number; height?: number }) => {
    onUpdateScene((prev) => {
      const nextPreset = prev.preset || 'custom';
      const nextWidth = patch.width ?? (prev.width && prev.width > 0 ? prev.width : 1600);
      const nextHeight = patch.height ?? (prev.height && prev.height > 0 ? prev.height : 1200);
      if (prev.preset === nextPreset && prev.width === nextWidth && prev.height === nextHeight) {
        return prev;
      }
      return {
        ...prev,
        preset: nextPreset,
        width: nextWidth,
        height: nextHeight,
      };
    });
  };

  const widthDraft = useDimensionDraft(scene.width, 1600, effectivePreset, (nextWidth) =>
    commitCustomDimension({ width: nextWidth }),
  );
  const heightDraft = useDimensionDraft(scene.height, 1200, effectivePreset, (nextHeight) =>
    commitCustomDimension({ height: nextHeight }),
  );

  const primaryPaletteSource =
    activeResolvedSlot?.source ||
    activeSlotOv.source ||
    scene.images?.[0] ||
    resolvedSlots.find((s) => s.source)?.source ||
    '';

  const patchSlot = (slotId: string, patch: Partial<SlotOverride>) => {
    onUpdateScene((prev) => ({
      ...prev,
      slots: {
        ...(prev.slots || {}),
        [slotId]: {
          ...(prev.slots?.[slotId] || {}),
          ...patch,
        },
      },
    }));
  };

  const resetSlot = (slotId: string) => {
    onUpdateScene((prev) => {
      const nextSlots = { ...(prev.slots || {}) };
      const existing = nextSlots[slotId];
      if (existing?.source) {
        nextSlots[slotId] = { source: existing.source };
      } else {
        delete nextSlots[slotId];
      }
      return { ...prev, slots: nextSlots };
    });
  };

  const resetSlotImageAdjust = (slotId: string) => {
    patchSlot(slotId, {
      imageFit: undefined,
      imageScale: undefined,
      panX: undefined,
      panY: undefined,
    });
  };

  const clampPan = (v: number) => Math.max(-1, Math.min(1, Math.round(v * 100) / 100));

  const patchBg = (patch: Partial<BackgroundConfig>) => {
    onUpdateScene((prev) => ({
      ...prev,
      background: {
        ...(prev.background || {}),
        ...patch,
      },
    }));
  };

  const resetBg = () => {
    onUpdateScene((prev) => ({
      ...prev,
      background: { type: 'solid', color: '#EEEEEE', pattern: 'none' },
    }));
  };

  const patchFrame = (patch: Partial<FrameConfig>) => {
    onUpdateScene((prev) => ({
      ...prev,
      frame: {
        ...(prev.frame || {}),
        ...patch,
      },
    }));
  };

  const resetShadow = () => {
    patchFrame({
      shadow: '',
      shadowBlur: undefined,
      shadowOffsetX: undefined,
      shadowOffsetY: undefined,
      shadowOpacity: undefined,
      shadowColor: undefined,
    });
  };

  const resetFrame = () => {
    onUpdateScene((prev) => ({
      ...prev,
      frame: { type: 'none', shadow: '' },
    }));
  };

  const patchOverlay = (patch: Partial<OverlayConfig>) => {
    onUpdateScene((prev) => ({
      ...prev,
      overlay: {
        ...(prev.overlay || {}),
        ...patch,
      },
    }));
  };

  const resetOverlay = () => {
    onUpdateScene((prev) => ({
      ...prev,
      overlay: { position: 'top-left', fontFamily: 'Plus Jakarta Sans' },
    }));
  };

  const renderImageAdjustControls = (slotId: string, ov: SlotOverride) => {
    const imgScale = ov.imageScale && ov.imageScale > 0 ? ov.imageScale : 1;
    const panX = ov.panX || 0;
    const panY = ov.panY || 0;
    const fit = ov.imageFit || 'cover';

    return (
      <div className="space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[11.5px] font-medium text-[var(--ink-12)]">
            Image Crop &amp; Pan ({slotId})
          </span>
          <button
            type="button"
            onClick={() => resetSlotImageAdjust(slotId)}
            className="tactile-btn h-6 px-2 rounded-[5px] text-[10.5px] inline-flex items-center gap-1 cursor-pointer"
          >
            <RotateCcw className="w-2.5 h-2.5" />
            Reset Image
          </button>
        </div>

        <div className="flex items-center justify-between">
          <span className="text-[11.5px] text-[var(--ink-11)]">Image Fit</span>
          <div className="inline-flex p-0.5 rounded-[6px] bg-[var(--ink-3)]">
            {(['cover', 'contain'] as const).map((mode) => {
              const active = fit === mode;
              return (
                <button
                  key={mode}
                  type="button"
                  aria-pressed={active}
                  onClick={() => patchSlot(slotId, { imageFit: mode })}
                  className={`h-6 px-2.5 rounded-[4px] text-[11px] font-medium capitalize cursor-pointer ${
                    active
                      ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                      : 'text-[var(--ink-11)]'
                  }`}
                >
                  {mode}
                </button>
              );
            })}
          </div>
        </div>

        <div className="space-y-1">
          <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
            <span>Image Zoom</span>
            <span className="font-mono tabular-nums">{imgScale.toFixed(2)}×</span>
          </div>
          <input
            type="range"
            aria-label="Image zoom"
            min={0.5}
            max={3}
            step={0.05}
            value={imgScale}
            onChange={(e) => patchSlot(slotId, { imageScale: Number(e.target.value) })}
            className="w-full accent-[var(--ink-12)]"
          />
        </div>

        <div className="flex items-center justify-between gap-2 pt-0.5">
          <span className="text-[11px] text-[var(--ink-10)]">
            Nudge Position (Default: Top)
          </span>
          <div className="inline-flex items-center gap-1">
            <button
              type="button"
              aria-label="Pan image left"
              onClick={() => patchSlot(slotId, { panX: clampPan(panX - 0.15) })}
              className="tactile-btn w-6 h-6 rounded-[5px] inline-flex items-center justify-center cursor-pointer"
            >
              <ArrowLeft className="w-3 h-3" />
            </button>
            <button
              type="button"
              aria-label="Pan image up"
              title="Scroll down / move image up"
              onClick={() => patchSlot(slotId, { panY: clampPan(panY - 0.15) })}
              className="tactile-btn w-6 h-6 rounded-[5px] inline-flex items-center justify-center cursor-pointer"
            >
              <ArrowUp className="w-3 h-3" />
            </button>
            <button
              type="button"
              aria-label="Reset image pan"
              title="Reset to top-center"
              onClick={() => patchSlot(slotId, { panX: 0, panY: 0 })}
              className="tactile-btn h-6 px-1.5 rounded-[5px] text-[10px] font-medium cursor-pointer"
            >
              Top
            </button>
            <button
              type="button"
              aria-label="Pan image down"
              title="Scroll up / move image down"
              onClick={() => patchSlot(slotId, { panY: clampPan(panY + 0.15) })}
              className="tactile-btn w-6 h-6 rounded-[5px] inline-flex items-center justify-center cursor-pointer"
            >
              <ArrowDown className="w-3 h-3" />
            </button>
            <button
              type="button"
              aria-label="Pan image right"
              onClick={() => patchSlot(slotId, { panX: clampPan(panX + 0.15) })}
              className="tactile-btn w-6 h-6 rounded-[5px] inline-flex items-center justify-center cursor-pointer"
            >
              <ArrowRight className="w-3 h-3" />
            </button>
          </div>
        </div>

        <div className="grid grid-cols-2 gap-2">
          <label className="space-y-1 block">
            <div className="flex justify-between text-[11px] text-[var(--ink-11)]">
              <span>Pan X</span>
              <span className="font-mono">{panX.toFixed(2)}</span>
            </div>
            <input
              type="range"
              aria-label="Image pan X"
              min={-1}
              max={1}
              step={0.05}
              value={panX}
              onChange={(e) => patchSlot(slotId, { panX: Number(e.target.value) })}
              className="w-full accent-[var(--ink-12)]"
            />
          </label>
          <label className="space-y-1 block">
            <div className="flex justify-between text-[11px] text-[var(--ink-11)]">
              <span>Pan Y</span>
              <span className="font-mono">{panY.toFixed(2)}</span>
            </div>
            <input
              type="range"
              aria-label="Image pan Y"
              min={-1}
              max={1}
              step={0.05}
              value={panY}
              onChange={(e) => patchSlot(slotId, { panY: Number(e.target.value) })}
              className="w-full accent-[var(--ink-12)]"
            />
          </label>
        </div>
      </div>
    );
  };

  const handleAddImageUrl = () => {
    const trimmed = imageUrlInput.trim();
    if (!trimmed) return;
    onUpdateScene((prev) => ({
      ...prev,
      images: [...(prev.images || []), trimmed],
    }));
    setImageUrlInput('');
  };

  const runUploadAction = async (fn: () => Promise<void>, fallbackMessage: string) => {
    setLocalUploadError(null);
    onClearUploadError?.();
    try {
      await fn();
    } catch (err) {
      setLocalUploadError(err instanceof Error ? err.message : fallbackMessage);
    }
  };

  const handleSavePresetClick = async () => {
    const trimmed = presetName.trim();
    if (!trimmed) return;
    setSavingPreset(true);
    setLocalPresetError(null);
    onClearPresetError?.();
    try {
      const ok = await onSavePreset(trimmed);
      if (ok !== false) {
        setPresetName('');
      }
    } catch (err) {
      setLocalPresetError(err instanceof Error ? err.message : 'Failed to save preset.');
    } finally {
      setSavingPreset(false);
    }
  };

  const handleDeletePresetClick = async (id: string) => {
    setDeletingPresetId(id);
    setLocalPresetError(null);
    onClearPresetError?.();
    try {
      await onDeletePreset(id);
    } catch (err) {
      setLocalPresetError(err instanceof Error ? err.message : 'Failed to delete preset.');
    } finally {
      setDeletingPresetId((cur) => (cur === id ? null : cur));
    }
  };

  return (
    <aside
      aria-label="Inspector"
      data-keep-slot-focus="true"
      className="w-[348px] shrink-0 h-full flex flex-col border-l border-[var(--ink-6)] bg-[var(--ink-1)]"
    >
      <div className="p-2.5 border-b border-[var(--ink-6)]">
        <div
          role="tablist"
          aria-label="Inspector sections"
          className="grid grid-cols-5 gap-1 p-0.5 rounded-[7px] bg-[var(--ink-3)]"
        >
          {(
            [
              { id: 'slots', label: 'Slots' },
              { id: 'background', label: 'Backdrop' },
              { id: 'frame', label: 'Frame' },
              { id: 'text', label: 'Text' },
              { id: 'export', label: 'Export' },
            ] as const
          ).map((tab) => {
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => onTabChange(tab.id)}
                className={`h-7 px-1 rounded-[5px] text-[11.5px] font-medium cursor-pointer transition-colors ${
                  active
                    ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-[0_1px_2px_0_rgb(33_32_28/0.1),0_0_0_1px_rgb(33_32_28/0.07)]'
                    : 'text-[var(--ink-11)] hover:text-[var(--ink-12)]'
                }`}
              >
                {tab.label}
              </button>
            );
          })}
        </div>
      </div>

      {effectiveUploadError && (
        <div
          role="alert"
          className="mx-3 mt-2.5 px-2.5 py-2 rounded-[6px] bg-red-50 border border-red-200 text-red-800 text-[11.5px] flex items-start justify-between gap-2 shrink-0"
        >
          <span className="leading-snug">{effectiveUploadError}</span>
          <button
            type="button"
            aria-label="Dismiss upload error"
            onClick={() => {
              setLocalUploadError(null);
              onClearUploadError?.();
            }}
            className="shrink-0 text-red-600 hover:text-red-900 cursor-pointer"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      <div className="flex-1 overflow-y-auto p-4 space-y-5">
        {activeTab === 'slots' && (
          <>
            <section className="space-y-2.5">
              <div className="flex items-center justify-between">
                <h3 className="text-[12.5px] font-medium text-[var(--ink-12)]">Media Pool</h3>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={onOpenCapture}
                    className="tactile-btn h-7 px-2 rounded-[6px] text-[11.5px] font-medium inline-flex items-center gap-1 cursor-pointer"
                  >
                    <Globe className="w-3 h-3" />
                    Capture Page
                  </button>
                  <button
                    type="button"
                    onClick={() => poolUploadRef.current?.click()}
                    className="tactile-btn h-7 px-2 rounded-[6px] text-[11.5px] font-medium inline-flex items-center gap-1 cursor-pointer"
                  >
                    <Upload className="w-3 h-3" />
                    Upload
                  </button>
                </div>
                <input
                  ref={poolUploadRef}
                  type="file"
                  aria-label="Upload media pool images"
                  accept="image/*"
                  multiple
                  className="hidden"
                  onChange={(e) => {
                    const files = e.target.files ? Array.from(e.target.files) : [];
                    if (files.length > 0) {
                      void runUploadAction(() => onUploadFiles(files), 'Image upload failed.');
                    }
                    e.target.value = '';
                  }}
                />
              </div>

              <div className="flex gap-1.5">
                <input
                  type="text"
                  value={imageUrlInput}
                  onChange={(e) => setImageUrlInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleAddImageUrl();
                    }
                  }}
                  placeholder="Paste image URL or data: URI"
                  className="tactile-well flex-1 h-8 px-2.5 rounded-[6px] text-[12px] placeholder:text-[var(--ink-9)]"
                />
                <button
                  type="button"
                  onClick={handleAddImageUrl}
                  className="tactile-btn h-8 px-2.5 rounded-[6px] text-[12px] font-medium cursor-pointer shrink-0"
                >
                  Add Image
                </button>
              </div>

              <div className="flex items-center justify-between pt-0.5">
                <span className="text-[11.5px] text-[var(--ink-11)]">Auto-fill empty slots</span>
                <div className="inline-flex p-0.5 rounded-[6px] bg-[var(--ink-3)]">
                  {(['cycle', 'blank'] as const).map((mode) => {
                    const active = (scene.autoFill || 'cycle') === mode;
                    return (
                      <button
                        key={mode}
                        type="button"
                        aria-pressed={active}
                        onClick={() => onUpdateScene((p) => ({ ...p, autoFill: mode }))}
                        className={`h-6 px-2.5 rounded-[4px] text-[11px] font-medium capitalize cursor-pointer ${
                          active
                            ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                            : 'text-[var(--ink-11)]'
                        }`}
                      >
                        {mode}
                      </button>
                    );
                  })}
                </div>
              </div>

              {(scene.images || []).length > 0 && (
                <div className="space-y-1.5 pt-1">
                  {(scene.images || []).map((imgSrc, idx) => {
                    const thumb = assetPreviewSrc(imgSrc);
                    return (
                      <div
                        key={`${imgSrc}-${idx}`}
                        className="flex items-center gap-2 p-1.5 rounded-[7px] bg-[var(--surface-top)] shadow-[0_0_0_1px_rgb(33_32_28/0.08)]"
                      >
                        {thumb ? (
                          <img
                            src={thumb}
                            alt={`Pool item ${idx + 1}`}
                            className="w-8 h-8 rounded-[4px] object-cover bg-[var(--ink-3)] shrink-0"
                          />
                        ) : (
                          <div className="w-8 h-8 rounded-[4px] bg-[var(--ink-3)] flex items-center justify-center text-[10px] text-[var(--ink-10)] shrink-0">
                            IMG
                          </div>
                        )}
                        <span className="flex-1 min-w-0 truncate text-[11.5px] font-mono text-[var(--ink-11)]">
                          {imgSrc}
                        </span>
                        <button
                          type="button"
                          title="Extract colors from this image"
                          aria-label={`Extract colors from pool image ${idx + 1}`}
                          onClick={() => void Promise.resolve(onMatchPalette(imgSrc)).catch(() => {})}
                          className="w-7 h-7 rounded-[5px] inline-flex items-center justify-center text-[var(--ink-11)] hover:bg-[var(--ink-3)] hover:text-[var(--ink-12)] cursor-pointer"
                        >
                          <Palette className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          aria-label={`Remove pool image ${idx + 1}`}
                          onClick={() =>
                            onUpdateScene((prev) => ({
                              ...prev,
                              images: (prev.images || []).filter((_, i) => i !== idx),
                            }))
                          }
                          className="w-7 h-7 rounded-[5px] inline-flex items-center justify-center text-[var(--ink-10)] hover:bg-red-50 hover:text-red-700 cursor-pointer"
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    );
                  })}
                </div>
              )}
            </section>

            {/* Palette Match Card */}
            <section className="p-3 rounded-[8px] bg-[var(--ink-2)] shadow-[0_0_0_1px_rgb(33_32_28/0.07)] space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="text-[12px] font-medium text-[var(--ink-12)]">Smart Palette Match</div>
                  <div className="text-[11px] text-[var(--ink-10)]">
                    Extract gradient & text contrast from screenshot
                  </div>
                </div>
                <button
                  type="button"
                  disabled={!primaryPaletteSource || paletteLoading}
                  onClick={() =>
                    primaryPaletteSource &&
                    void Promise.resolve(onMatchPalette(primaryPaletteSource)).catch(() => {})
                  }
                  className="tactile-btn h-8 px-2.5 rounded-[6px] text-[11.5px] font-medium inline-flex items-center gap-1.5 cursor-pointer disabled:opacity-50 shrink-0"
                >
                  {paletteLoading ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <Sparkles className="w-3.5 h-3.5" />
                  )}
                  Match Palette
                </button>
              </div>

              {paletteError && (
                <div className="text-[11.5px] text-red-700 bg-red-50 border border-red-200 rounded-[6px] px-2.5 py-1.5">
                  {paletteError}
                </div>
              )}

              {paletteResult && (
                <div className="space-y-2 pt-1">
                  <div className="flex items-center gap-1.5">
                    {(paletteResult.palette || []).map((hex) => (
                      <button
                        key={hex}
                        type="button"
                        title={`Use solid ${hex}`}
                        onClick={() => patchBg({ type: 'solid', color: hex })}
                        style={{ backgroundColor: hex }}
                        className="w-6 h-6 rounded-full ring-1 ring-black/15 cursor-pointer"
                      />
                    ))}
                    <span className="ml-auto text-[11px] font-mono text-[var(--ink-10)]">
                      Text {paletteResult.foreground}
                    </span>
                  </div>
                  <div className="grid grid-cols-2 gap-1.5">
                    {(paletteResult.suggestedGradients || []).map((stops, idx) => (
                      <button
                        key={`${stops.join('-')}-${idx}`}
                        type="button"
                        onClick={() => {
                          patchBg({ type: 'linear', colors: stops, angle: 135 });
                          patchOverlay({
                            titleColor: paletteResult.foreground,
                            subtitleColor: paletteResult.foreground,
                          });
                        }}
                        style={{
                          background: `linear-gradient(135deg, ${stops[0]}, ${stops[1] || stops[0]})`,
                        }}
                        className="h-7 rounded-[6px] ring-1 ring-black/10 text-[10.5px] font-medium px-2 text-left truncate cursor-pointer"
                      >
                        <span
                          style={{ color: paletteResult.foreground }}
                          className="drop-shadow-[0_1px_1px_rgba(0,0,0,0.2)]"
                        >
                          Gradient {idx + 1}
                        </span>
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </section>

            {/* Per-Slot Assignments */}
            <section className="space-y-2">
              <div className="flex items-center justify-between">
                <h3 className="text-[12.5px] font-medium text-[var(--ink-12)]">
                  Template Slots ({resolvedSlots.length})
                </h3>
              </div>
              <div className="space-y-2">
                {resolvedSlots.map((slot) => {
                  const ov = scene.slots?.[slot.id] || {};
                  const selected = slot.id === activeSlotId;
                  const thumb = slot.source ? assetPreviewSrc(slot.source) : null;

                  return (
                    <div
                      key={slot.id}
                      onClick={() => onSelectSlot(slot.id)}
                      className={`p-2.5 rounded-[8px] bg-[var(--surface-top)] transition-shadow cursor-pointer space-y-2 ${
                        selected
                          ? 'ring-2 ring-indigo-500 shadow-xs'
                          : 'shadow-[0_0_0_1px_rgb(33_32_28/0.08)]'
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <span className="text-[12px] font-mono font-medium text-[var(--ink-12)]">
                            {slot.id}
                          </span>
                          {slot.hero === 1 && (
                            <span className="px-1.5 py-0.5 rounded-full bg-indigo-50 text-indigo-700 text-[10px] font-medium">
                              Hero
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-1">
                          <button
                            type="button"
                            aria-label={slot.visible ? `Hide ${slot.id}` : `Show ${slot.id}`}
                            onClick={(e) => {
                              e.stopPropagation();
                              patchSlot(slot.id, { visible: !slot.visible });
                            }}
                            className="w-6 h-6 rounded-[5px] inline-flex items-center justify-center text-[var(--ink-10)] hover:bg-[var(--ink-3)] cursor-pointer"
                          >
                            {slot.visible ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
                          </button>
                          <label
                            onClick={(e) => e.stopPropagation()}
                            className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] font-medium inline-flex items-center gap-1 cursor-pointer"
                          >
                            <ImagePlus className="w-3 h-3" />
                            {ov.source ? 'Replace' : 'Upload'}
                            <input
                              type="file"
                              accept="image/*"
                              className="hidden"
                              onChange={(e) => {
                                const file = e.target.files?.[0];
                                if (file) {
                                  void runUploadAction(
                                    () => onUploadFiles([file], slot.id),
                                    'Image upload failed.',
                                  );
                                }
                                e.target.value = '';
                              }}
                            />
                          </label>
                          {ov.source && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                patchSlot(slot.id, { source: undefined });
                              }}
                              className="h-6 px-1.5 rounded-[5px] text-[11px] text-[var(--ink-10)] hover:bg-[var(--ink-3)] cursor-pointer"
                            >
                              Clear
                            </button>
                          )}
                        </div>
                      </div>

                      <div className="flex items-center gap-2">
                        {thumb ? (
                          <img
                            src={thumb}
                            alt={slot.id}
                            className="w-9 h-7 rounded-[4px] object-cover bg-[var(--ink-3)] shrink-0"
                          />
                        ) : (
                          <div className="w-9 h-7 rounded-[4px] bg-[var(--ink-3)] flex items-center justify-center text-[10px] text-[var(--ink-9)] shrink-0">
                            Empty
                          </div>
                        )}
                        <input
                          type="text"
                          value={ov.source ?? ''}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(e) => patchSlot(slot.id, { source: e.target.value || undefined })}
                          placeholder={slot.source ? `Auto: ${slot.source}` : 'Override source or auto-fill'}
                          className="tactile-well flex-1 h-7 px-2 rounded-[5px] text-[11.5px] font-mono placeholder:text-[var(--ink-9)]"
                        />
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>

            {/* Quick Image Crop, Zoom & Pan */}
            <section className="p-3 rounded-[8px] bg-[var(--ink-2)] shadow-[0_0_0_1px_rgb(33_32_28/0.07)]">
              {activeSlotId && activeSlotSpec ? (
                renderImageAdjustControls(activeSlotId, activeSlotOv)
              ) : (
                <div className="text-[11.5px] text-[var(--ink-10)]">
                  Click any slot on the canvas or list above to focus and adjust image zoom &amp; pan.
                </div>
              )}
            </section>
          </>
        )}

        {activeTab === 'background' && (
          <>
            <section className="space-y-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="block text-[12.5px] font-medium text-[var(--ink-12)]">Fill Type</span>
                <button
                  type="button"
                  onClick={resetBg}
                  className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] inline-flex items-center gap-1 cursor-pointer"
                >
                  <RotateCcw className="w-3 h-3" />
                  Reset Backdrop
                </button>
              </div>
              <div className="grid grid-cols-5 gap-1 p-0.5 rounded-[7px] bg-[var(--ink-3)]">
                {(['solid', 'linear', 'radial', 'mesh', 'image'] as const).map((t) => {
                  const active = bgType === t;
                  return (
                    <button
                      key={t}
                      type="button"
                      aria-pressed={active}
                      onClick={() => {
                        const colors =
                          bg.colors && bg.colors.length >= 2
                            ? bg.colors
                            : ['#6366F1', '#EC4899'];
                        patchBg({
                          type: t,
                          colors: t === 'mesh' && colors.length < 3 ? ['#0F172A', '#4F46E5', '#EC4899', '#06B6D4'] : colors,
                        });
                      }}
                      className={`h-7 rounded-[5px] text-[11px] font-medium capitalize cursor-pointer ${
                        active
                          ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                          : 'text-[var(--ink-11)]'
                      }`}
                    >
                      {t}
                    </button>
                  );
                })}
              </div>

              {bgType === 'solid' && (
                <div className="space-y-2.5 pt-1">
                  <div className="flex items-center gap-2">
                    <input
                      type="color"
                      aria-label="Solid background color"
                      value={/^#[0-9a-fA-F]{6}$/.test(bg.color || '') ? bg.color : '#EEEEEE'}
                      onChange={(e) => patchBg({ color: e.target.value })}
                      className="w-9 h-8 rounded-[6px] border border-[var(--ink-6)] cursor-pointer bg-transparent p-0.5"
                    />
                    <input
                      type="text"
                      value={bg.color || '#EEEEEE'}
                      onChange={(e) => patchBg({ color: e.target.value })}
                      className="tactile-well flex-1 h-8 px-2.5 rounded-[6px] text-[12px] font-mono"
                    />
                  </div>
                </div>
              )}

              {(bgType === 'linear' || bgType === 'radial' || bgType === 'mesh') && (
                <div className="space-y-3 pt-1">
                  {bgType === 'linear' && (
                    <div className="space-y-1">
                      <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                        <span>Gradient Angle</span>
                        <span className="font-mono tabular-nums">{bg.angle ?? 135}°</span>
                      </div>
                      <input
                        type="range"
                        min={0}
                        max={360}
                        value={bg.angle ?? 135}
                        onChange={(e) => patchBg({ angle: Number(e.target.value) })}
                        className="w-full accent-[var(--ink-12)]"
                      />
                    </div>
                  )}

                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <span className="text-[11.5px] text-[var(--ink-11)]">Color Stops</span>
                      {(bg.colors || ['#6366F1', '#EC4899']).length < 5 && (
                        <button
                          type="button"
                          onClick={() =>
                            patchBg({
                              colors: [...(bg.colors || ['#6366F1', '#EC4899']), '#06B6D4'],
                            })
                          }
                          className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] inline-flex items-center gap-1 cursor-pointer"
                        >
                          <Plus className="w-3 h-3" />
                          Stop
                        </button>
                      )}
                    </div>
                    <div className="space-y-1.5">
                      {(bg.colors && bg.colors.length > 0 ? bg.colors : ['#6366F1', '#EC4899']).map(
                        (col, idx, arr) => (
                          <div key={idx} className="flex items-center gap-2">
                            <input
                              type="color"
                              value={/^#[0-9a-fA-F]{6}$/.test(col) ? col : '#6366F1'}
                              onChange={(e) => {
                                const next = [...arr];
                                next[idx] = e.target.value;
                                patchBg({ colors: next });
                              }}
                              className="w-8 h-7 rounded-[5px] border border-[var(--ink-6)] p-0.5 cursor-pointer"
                            />
                            <input
                              type="text"
                              value={col}
                              onChange={(e) => {
                                const next = [...arr];
                                next[idx] = e.target.value;
                                patchBg({ colors: next });
                              }}
                              className="tactile-well flex-1 h-7 px-2 rounded-[5px] text-[12px] font-mono"
                            />
                            {arr.length > 2 && (
                              <button
                                type="button"
                                onClick={() => patchBg({ colors: arr.filter((_, i) => i !== idx) })}
                                className="w-7 h-7 rounded-[5px] inline-flex items-center justify-center text-[var(--ink-10)] hover:text-red-700 cursor-pointer"
                              >
                                <Trash2 className="w-3.5 h-3.5" />
                              </button>
                            )}
                          </div>
                        ),
                      )}
                    </div>
                  </div>
                </div>
              )}

              {bgType === 'image' && (
                <div className="space-y-3 pt-1">
                  <div className="flex gap-1.5">
                    <input
                      type="text"
                      value={bg.image || ''}
                      onChange={(e) => patchBg({ image: e.target.value })}
                      placeholder="asset://... or image URL"
                      className="tactile-well flex-1 h-8 px-2.5 rounded-[6px] text-[12px] font-mono"
                    />
                    <button
                      type="button"
                      onClick={() => bgUploadRef.current?.click()}
                      className="tactile-btn h-8 px-2.5 rounded-[6px] text-[12px] font-medium cursor-pointer"
                    >
                      Upload
                    </button>
                    <input
                      ref={bgUploadRef}
                      type="file"
                      aria-label="Upload background image"
                      accept="image/*"
                      className="hidden"
                      onChange={(e) => {
                        const file = e.target.files?.[0];
                        if (file) {
                          void runUploadAction(
                            () => onUploadBgImage(file),
                            'Background image upload failed.',
                          );
                        }
                        e.target.value = '';
                      }}
                    />
                  </div>
                  <div className="space-y-1">
                    <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                      <span>Blur</span>
                      <span className="font-mono tabular-nums">{bg.blur ?? 0}px</span>
                    </div>
                    <input
                      type="range"
                      min={0}
                      max={100}
                      value={bg.blur ?? 0}
                      onChange={(e) => patchBg({ blur: Number(e.target.value) })}
                      className="w-full accent-[var(--ink-12)]"
                    />
                  </div>
                  <div className="space-y-1">
                    <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                      <span>Dim Overlay</span>
                      <span className="font-mono tabular-nums">{Math.round((bg.dim ?? 0) * 100)}%</span>
                    </div>
                    <input
                      type="range"
                      min={0}
                      max={0.9}
                      step={0.05}
                      value={bg.dim ?? 0}
                      onChange={(e) => patchBg({ dim: Number(e.target.value) })}
                      className="w-full accent-[var(--ink-12)]"
                    />
                  </div>
                </div>
              )}
            </section>

            {/* Curated Swatches */}
            <section className="space-y-2">
              <span className="block text-[12px] font-medium text-[var(--ink-11)]">Curated Dribbble Swatches</span>
              <div className="grid grid-cols-4 gap-2">
                {CURATED_GRADIENTS.map((swatch) => (
                  <button
                    key={swatch.name}
                    type="button"
                    title={swatch.name}
                    onClick={() =>
                      patchBg({
                        type: swatch.type,
                        colors: swatch.colors,
                        angle: swatch.angle ?? 135,
                      })
                    }
                    style={{
                      background:
                        swatch.type === 'mesh'
                          ? `radial-gradient(circle at 20% 20%, ${swatch.colors[1]}, transparent 60%), radial-gradient(circle at 80% 80%, ${swatch.colors[2]}, ${swatch.colors[0]})`
                          : `linear-gradient(${swatch.angle ?? 135}deg, ${swatch.colors.join(', ')})`,
                    }}
                    className="h-9 rounded-[7px] ring-1 ring-black/10 hover:scale-[1.03] transition-transform cursor-pointer"
                  />
                ))}
              </div>
              <div className="flex items-center gap-2 pt-1">
                {CURATED_SOLIDS.map((solid) => (
                  <button
                    key={solid.name}
                    type="button"
                    title={solid.name}
                    onClick={() => patchBg({ type: 'solid', color: solid.color })}
                    style={{ backgroundColor: solid.color }}
                    className="w-7 h-7 rounded-full ring-1 ring-black/15 hover:scale-105 transition-transform cursor-pointer"
                  />
                ))}
              </div>
            </section>

            {/* Pattern Overlay */}
            <section className="space-y-2.5 pt-2 border-t border-[var(--ink-6)]">
              <span className="block text-[12.5px] font-medium text-[var(--ink-12)]">Surface Pattern</span>
              <div className="grid grid-cols-4 gap-1 p-0.5 rounded-[7px] bg-[var(--ink-3)]">
                {(['none', 'dots', 'grid', 'noise'] as const).map((pat) => {
                  const active = (bg.pattern || 'none') === pat;
                  return (
                    <button
                      key={pat}
                      type="button"
                      aria-pressed={active}
                      onClick={() => patchBg({ pattern: pat })}
                      className={`h-7 rounded-[5px] text-[11px] font-medium capitalize cursor-pointer ${
                        active
                          ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                          : 'text-[var(--ink-11)]'
                      }`}
                    >
                      {pat}
                    </button>
                  );
                })}
              </div>

              {(bg.pattern || 'none') !== 'none' && (
                <div className="space-y-2 pt-1">
                  <div className="space-y-1">
                    <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                      <span>Pattern Opacity</span>
                      <span className="font-mono tabular-nums">
                        {Math.round((bg.patternOpacity ?? 0.12) * 100)}%
                      </span>
                    </div>
                    <input
                      type="range"
                      min={0.02}
                      max={0.5}
                      step={0.02}
                      value={bg.patternOpacity ?? 0.12}
                      onChange={(e) => patchBg({ patternOpacity: Number(e.target.value) })}
                      className="w-full accent-[var(--ink-12)]"
                    />
                  </div>
                  {bg.pattern !== 'noise' && (
                    <div className="flex items-center gap-2">
                      <span className="text-[11.5px] text-[var(--ink-11)]">Color</span>
                      <input
                        type="text"
                        value={bg.patternColor || ''}
                        onChange={(e) => patchBg({ patternColor: e.target.value })}
                        placeholder="Auto contrast"
                        className="tactile-well flex-1 h-7 px-2 rounded-[5px] text-[12px] font-mono"
                      />
                    </div>
                  )}
                </div>
              )}
            </section>
          </>
        )}

        {activeTab === 'frame' && (
          <>
            <section className="space-y-3">
              <div className="flex items-center justify-between gap-2">
                <span className="block text-[12.5px] font-medium text-[var(--ink-12)]">Card Chrome Frame</span>
                <button
                  type="button"
                  onClick={resetFrame}
                  className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] inline-flex items-center gap-1 cursor-pointer"
                >
                  <RotateCcw className="w-3 h-3" />
                  Reset Frame
                </button>
              </div>
              <div className="grid grid-cols-4 gap-1 p-0.5 rounded-[7px] bg-[var(--ink-3)]">
                {(['none', 'browser', 'phone', 'glass'] as const).map((ft) => {
                  const active = (frame.type || 'none') === ft;
                  return (
                    <button
                      key={ft}
                      type="button"
                      aria-pressed={active}
                      onClick={() => patchFrame({ type: ft })}
                      className={`h-7 rounded-[5px] text-[11px] font-medium capitalize cursor-pointer ${
                        active
                          ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                          : 'text-[var(--ink-11)]'
                      }`}
                    >
                      {ft}
                    </button>
                  );
                })}
              </div>

              {frame.type === 'browser' && (
                <div className="space-y-2">
                  <input
                    type="text"
                    value={frame.browserTitle || ''}
                    onChange={(e) => patchFrame({ browserTitle: e.target.value })}
                    placeholder="Window title (e.g. CoverCraft)"
                    className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12px]"
                  />
                  <input
                    type="text"
                    value={frame.browserUrl || ''}
                    onChange={(e) => patchFrame({ browserUrl: e.target.value })}
                    placeholder="Address bar URL (e.g. covercraft.app)"
                    className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12px] font-mono"
                  />
                  <div className="flex items-center gap-2">
                    <span className="text-[11.5px] text-[var(--ink-11)]">Bar Color</span>
                    <input
                      type="text"
                      value={frame.bezelColor || ''}
                      onChange={(e) => patchFrame({ bezelColor: e.target.value })}
                      placeholder="#F8FAFC"
                      className="tactile-well flex-1 h-7 px-2 rounded-[5px] text-[12px] font-mono"
                    />
                  </div>
                </div>
              )}

              {frame.type === 'phone' && (
                <div className="flex items-center gap-2">
                  <span className="text-[11.5px] text-[var(--ink-11)]">Bezel Color</span>
                  <input
                    type="text"
                    value={frame.bezelColor || ''}
                    onChange={(e) => patchFrame({ bezelColor: e.target.value })}
                    placeholder="#0F172A"
                    className="tactile-well flex-1 h-7 px-2 rounded-[5px] text-[12px] font-mono"
                  />
                </div>
              )}

              {frame.type === 'glass' && (
                <div className="space-y-1">
                  <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                    <span>Glass Frost Opacity</span>
                    <span className="font-mono tabular-nums">
                      {Math.round((frame.glassOpacity ?? 0.28) * 100)}%
                    </span>
                  </div>
                  <input
                    type="range"
                    min={0.05}
                    max={0.9}
                    step={0.05}
                    value={frame.glassOpacity ?? 0.28}
                    onChange={(e) => patchFrame({ glassOpacity: Number(e.target.value) })}
                    className="w-full accent-[var(--ink-12)]"
                  />
                </div>
              )}

              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="block text-[11.5px] text-[var(--ink-11)]">Shadow Preset</span>
                  <button
                    type="button"
                    onClick={resetShadow}
                    className="tactile-btn h-5 px-1.5 rounded-[4px] text-[10.5px] inline-flex items-center gap-1 cursor-pointer"
                  >
                    <RotateCcw className="w-2.5 h-2.5" />
                    Reset Shadow
                  </button>
                </div>
                <div className="grid grid-cols-4 gap-1">
                  {(
                    [
                      { id: '', label: 'Auto' },
                      { id: 'none', label: 'Off' },
                      { id: 'xs', label: 'XS' },
                      { id: 'sm', label: 'SM' },
                      { id: 'md', label: 'MD' },
                      { id: 'lg', label: 'LG' },
                      { id: 'xl', label: 'XL' },
                      { id: '2xl', label: '2XL' },
                      { id: 'float', label: 'Float' },
                      { id: 'ambient', label: 'Ambient' },
                      { id: 'hard', label: 'Hard' },
                      { id: 'custom', label: 'Custom' },
                    ] as const
                  ).map((sh) => {
                    const active = (frame.shadow || '') === sh.id;
                    return (
                      <button
                        key={sh.label}
                        type="button"
                        aria-pressed={active}
                        onClick={() => patchFrame({ shadow: sh.id })}
                        className={`h-7 rounded-[5px] text-[11px] font-medium cursor-pointer ${
                          active
                            ? 'bg-[var(--ink-12)] text-[var(--ink-1)]'
                            : 'bg-[var(--ink-3)] text-[var(--ink-11)] hover:text-[var(--ink-12)]'
                        }`}
                      >
                        {sh.label}
                      </button>
                    );
                  })}
                </div>

                {/* Custom Shadow Value Controls */}
                <div className="p-2.5 rounded-[7px] bg-[var(--ink-2)] shadow-[0_0_0_1px_rgb(33_32_28/0.06)] space-y-2">
                  <div className="flex items-center justify-between text-[11px] font-medium text-[var(--ink-11)]">
                    <span>Custom Shadow Values</span>
                    <div className="flex items-center gap-1.5">
                      <input
                        type="color"
                        aria-label="Shadow color picker"
                        value={/^#[0-9a-fA-F]{6}$/.test(frame.shadowColor || '') ? frame.shadowColor : '#000000'}
                        onChange={(e) =>
                          patchFrame({
                            shadow:
                              frame.shadow && frame.shadow !== 'none' ? frame.shadow : 'custom',
                            shadowColor: e.target.value,
                          })
                        }
                        className="w-6 h-5 rounded border border-[var(--ink-6)] cursor-pointer bg-transparent p-0"
                      />
                      <input
                        type="text"
                        aria-label="Shadow color hex"
                        value={frame.shadowColor || ''}
                        onChange={(e) =>
                          patchFrame({
                            shadow:
                              frame.shadow && frame.shadow !== 'none' ? frame.shadow : 'custom',
                            shadowColor: e.target.value,
                          })
                        }
                        placeholder="#000000"
                        className="tactile-well w-20 h-6 px-1.5 rounded-[4px] text-[11px] font-mono"
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-2 gap-2">
                    <label className="space-y-0.5 block">
                      <div className="flex justify-between text-[10.5px] text-[var(--ink-11)]">
                        <span>Blur</span>
                        <span className="font-mono tabular-nums">{frame.shadowBlur ?? 0}px</span>
                      </div>
                      <input
                        type="range"
                        aria-label="Shadow blur"
                        min={0}
                        max={200}
                        step={2}
                        value={frame.shadowBlur ?? 0}
                        onChange={(e) =>
                          patchFrame({
                            shadow:
                              frame.shadow && frame.shadow !== 'none' ? frame.shadow : 'custom',
                            shadowBlur: Number(e.target.value),
                          })
                        }
                        className="w-full accent-[var(--ink-12)]"
                      />
                    </label>
                    <label className="space-y-0.5 block">
                      <div className="flex justify-between text-[10.5px] text-[var(--ink-11)]">
                        <span>Opacity</span>
                        <span className="font-mono tabular-nums">
                          {Math.round((frame.shadowOpacity ?? 0) * 100)}%
                        </span>
                      </div>
                      <input
                        type="range"
                        aria-label="Shadow opacity"
                        min={0}
                        max={1}
                        step={0.02}
                        value={frame.shadowOpacity ?? 0}
                        onChange={(e) =>
                          patchFrame({
                            shadow:
                              frame.shadow && frame.shadow !== 'none' ? frame.shadow : 'custom',
                            shadowOpacity: Number(e.target.value),
                          })
                        }
                        className="w-full accent-[var(--ink-12)]"
                      />
                    </label>
                    <label className="space-y-0.5 block">
                      <div className="flex justify-between text-[10.5px] text-[var(--ink-11)]">
                        <span>Offset X</span>
                        <span className="font-mono tabular-nums">{frame.shadowOffsetX ?? 0}px</span>
                      </div>
                      <input
                        type="range"
                        aria-label="Shadow offset X"
                        min={-120}
                        max={120}
                        step={2}
                        value={frame.shadowOffsetX ?? 0}
                        onChange={(e) =>
                          patchFrame({
                            shadow:
                              frame.shadow && frame.shadow !== 'none' ? frame.shadow : 'custom',
                            shadowOffsetX: Number(e.target.value),
                          })
                        }
                        className="w-full accent-[var(--ink-12)]"
                      />
                    </label>
                    <label className="space-y-0.5 block">
                      <div className="flex justify-between text-[10.5px] text-[var(--ink-11)]">
                        <span>Offset Y</span>
                        <span className="font-mono tabular-nums">{frame.shadowOffsetY ?? 0}px</span>
                      </div>
                      <input
                        type="range"
                        aria-label="Shadow offset Y"
                        min={-120}
                        max={120}
                        step={2}
                        value={frame.shadowOffsetY ?? 0}
                        onChange={(e) =>
                          patchFrame({
                            shadow:
                              frame.shadow && frame.shadow !== 'none' ? frame.shadow : 'custom',
                            shadowOffsetY: Number(e.target.value),
                          })
                        }
                        className="w-full accent-[var(--ink-12)]"
                      />
                    </label>
                  </div>
                </div>
              </div>

              <div className="space-y-1">
                <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                  <span>Corner Radius Override</span>
                  <span className="font-mono tabular-nums">
                    {frame.radius && frame.radius > 0 ? `${frame.radius}px` : 'Template default'}
                  </span>
                </div>
                <input
                  type="range"
                  min={0}
                  max={120}
                  step={2}
                  value={frame.radius ?? 0}
                  onChange={(e) => patchFrame({ radius: Number(e.target.value) })}
                  className="w-full accent-[var(--ink-12)]"
                />
              </div>
            </section>

            {/* Selected Slot Fine-Tune */}
            <section className="space-y-3 pt-3 border-t border-[var(--ink-6)]">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[12.5px] font-medium text-[var(--ink-12)]">Slot Fine-Tune</span>
                {activeSlotId && (
                  <button
                    type="button"
                    onClick={() => resetSlot(activeSlotId)}
                    className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] inline-flex items-center gap-1 cursor-pointer"
                  >
                    <RotateCcw className="w-3 h-3" />
                    Reset
                  </button>
                )}
              </div>

              {resolvedSlots.length > 0 && (
                <div className="flex items-center gap-1.5">
                  <select
                    aria-label="Selected slot"
                    value={activeSlotId}
                    onChange={(e) => onSelectSlot(e.target.value || null)}
                    className="tactile-well flex-1 h-8 px-2.5 rounded-[6px] text-[12px] font-mono"
                  >
                    <option value="">Select a slot…</option>
                    {resolvedSlots.map((s) => (
                      <option key={s.id} value={s.id}>
                        {s.id}
                      </option>
                    ))}
                  </select>
                  {activeSlotId && (
                    <button
                      type="button"
                      onClick={() => onSelectSlot(null)}
                      className="tactile-btn h-8 px-2 rounded-[6px] text-[11px] cursor-pointer"
                    >
                      Unfocus
                    </button>
                  )}
                </div>
              )}

              {activeSlotId && activeSlotSpec && (
                <div className="space-y-3">
                  <label className="flex items-center justify-between text-[11.5px] text-[var(--ink-11)] cursor-pointer">
                    <span>Slot Visible</span>
                    <input
                      type="checkbox"
                      checked={activeSlotOv.visible !== undefined ? activeSlotOv.visible : true}
                      onChange={(e) => patchSlot(activeSlotId, { visible: e.target.checked })}
                      className="rounded border-[var(--ink-7)] accent-[var(--ink-12)]"
                    />
                  </label>

                  <div className="flex items-center justify-between">
                    <span className="text-[11.5px] text-[var(--ink-11)]">Image Fit</span>
                    <div className="inline-flex p-0.5 rounded-[6px] bg-[var(--ink-3)]">
                      {(['cover', 'contain'] as const).map((fit) => {
                        const active = (activeSlotOv.imageFit || 'cover') === fit;
                        return (
                          <button
                            key={fit}
                            type="button"
                            aria-pressed={active}
                            onClick={() => patchSlot(activeSlotId, { imageFit: fit })}
                            className={`h-6 px-2.5 rounded-[4px] text-[11px] font-medium capitalize cursor-pointer ${
                              active
                                ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                                : 'text-[var(--ink-11)]'
                            }`}
                          >
                            {fit}
                          </button>
                        );
                      })}
                    </div>
                  </div>

                  <div className="space-y-1">
                    <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                      <span>Scale</span>
                      <span className="font-mono tabular-nums">
                        {(activeSlotOv.scale || 1).toFixed(2)}×
                      </span>
                    </div>
                    <input
                      type="range"
                      aria-label="Slot scale"
                      min={0.5}
                      max={1.6}
                      step={0.02}
                      value={activeSlotOv.scale || 1}
                      onChange={(e) => patchSlot(activeSlotId, { scale: Number(e.target.value) })}
                      className="w-full accent-[var(--ink-12)]"
                    />
                  </div>

                  <div className="space-y-1">
                    <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                      <span>Rotation Offset</span>
                      <span className="font-mono tabular-nums">{activeSlotOv.rotation || 0}°</span>
                    </div>
                    <input
                      type="range"
                      aria-label="Slot rotation"
                      min={-45}
                      max={45}
                      step={1}
                      value={activeSlotOv.rotation || 0}
                      onChange={(e) => patchSlot(activeSlotId, { rotation: Number(e.target.value) })}
                      className="w-full accent-[var(--ink-12)]"
                    />
                  </div>

                  <div className="grid grid-cols-2 gap-2">
                    <label className="space-y-1 block">
                      <span className="text-[11px] text-[var(--ink-11)]">Offset X</span>
                      <input
                        type="number"
                        value={activeSlotOv.offsetX || 0}
                        onChange={(e) => patchSlot(activeSlotId, { offsetX: Number(e.target.value) })}
                        className="tactile-well w-full h-7 px-2 rounded-[5px] text-[12px] font-mono"
                      />
                    </label>
                    <label className="space-y-1 block">
                      <span className="text-[11px] text-[var(--ink-11)]">Offset Y</span>
                      <input
                        type="number"
                        value={activeSlotOv.offsetY || 0}
                        onChange={(e) => patchSlot(activeSlotId, { offsetY: Number(e.target.value) })}
                        className="tactile-well w-full h-7 px-2 rounded-[5px] text-[12px] font-mono"
                      />
                    </label>
                  </div>

                  <div className="pt-1 border-t border-[var(--ink-5)]">
                    {renderImageAdjustControls(activeSlotId, activeSlotOv)}
                  </div>

                  <div className="space-y-1">
                    <span className="text-[11.5px] text-[var(--ink-11)]">Slot Frame Override</span>
                    <select
                      aria-label="Slot frame override"
                      value={activeSlotOv.frameOverride || ''}
                      onChange={(e) =>
                        patchSlot(activeSlotId, { frameOverride: e.target.value || undefined })
                      }
                      className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12px]"
                    >
                      <option value="">Inherit global frame</option>
                      <option value="none">None</option>
                      <option value="browser">Browser</option>
                      <option value="phone">Phone</option>
                      <option value="glass">Glass</option>
                    </select>
                  </div>

                  <div className="space-y-1">
                    <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                      <span>Slot Corner Radius</span>
                      <span className="font-mono tabular-nums">
                        {activeSlotOv.radius && activeSlotOv.radius > 0
                          ? `${activeSlotOv.radius}px`
                          : 'Inherit'}
                      </span>
                    </div>
                    <input
                      type="range"
                      aria-label="Slot corner radius"
                      min={0}
                      max={120}
                      step={2}
                      value={activeSlotOv.radius ?? 0}
                      onChange={(e) => patchSlot(activeSlotId, { radius: Number(e.target.value) })}
                      className="w-full accent-[var(--ink-12)]"
                    />
                  </div>
                </div>
              )}
            </section>
          </>
        )}

        {activeTab === 'text' && (
          <section className="space-y-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[12.5px] font-medium text-[var(--ink-12)]">Typography &amp; Brand</span>
              <button
                type="button"
                onClick={resetOverlay}
                className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] inline-flex items-center gap-1 cursor-pointer"
              >
                <RotateCcw className="w-3 h-3" />
                Reset Text
              </button>
            </div>
            <label className="space-y-1 block">
              <span className="text-[11.5px] font-medium text-[var(--ink-11)]">Badge Pill</span>
              <input
                type="text"
                value={overlay.badge || ''}
                onChange={(e) => patchOverlay({ badge: e.target.value })}
                placeholder="NEW RELEASE · V2.0"
                className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12.5px]"
              />
            </label>

            <label className="space-y-1 block">
              <span className="text-[11.5px] font-medium text-[var(--ink-11)]">Headline Title</span>
              <input
                type="text"
                value={overlay.title || ''}
                onChange={(e) => patchOverlay({ title: e.target.value })}
                placeholder="Ship Dribbble-ready covers"
                className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12.5px]"
              />
            </label>

            <label className="space-y-1 block">
              <span className="text-[11.5px] font-medium text-[var(--ink-11)]">Subtitle</span>
              <input
                type="text"
                value={overlay.subtitle || ''}
                onChange={(e) => patchOverlay({ subtitle: e.target.value })}
                placeholder="Crisp showcase templates with instant SVG export"
                className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12.5px]"
              />
            </label>

            <div className="space-y-1">
              <label htmlFor="brand-logo-text" className="text-[11.5px] font-medium text-[var(--ink-11)]">
                Brand Logo Text
              </label>
              <div className="flex gap-1.5">
                <input
                  id="brand-logo-text"
                  type="text"
                  value={overlay.logoText || ''}
                  onChange={(e) => patchOverlay({ logoText: e.target.value })}
                  placeholder="CoverCraft"
                  className="tactile-well flex-1 h-8 px-2.5 rounded-[6px] text-[12.5px]"
                />
                <button
                  type="button"
                  onClick={() => logoUploadRef.current?.click()}
                  className="tactile-btn h-8 px-2.5 rounded-[6px] text-[11.5px] font-medium cursor-pointer"
                >
                  Logo Img
                </button>
                {overlay.logo && (
                  <button
                    type="button"
                    aria-label="Clear logo image"
                    onClick={() => patchOverlay({ logo: '' })}
                    className="tactile-btn h-8 px-2 rounded-[6px] text-[11.5px] text-[var(--ink-10)] hover:text-red-700 cursor-pointer"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                )}
                <input
                  ref={logoUploadRef}
                  type="file"
                  aria-label="Upload logo image"
                  accept="image/*"
                  className="hidden"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file) {
                      void runUploadAction(
                        () => onUploadLogoImage(file),
                        'Logo image upload failed.',
                      );
                    }
                    e.target.value = '';
                  }}
                />
              </div>
            </div>

            <div className="space-y-1.5">
              <span className="block text-[11.5px] font-medium text-[var(--ink-11)]">Position</span>
              <div className="grid grid-cols-2 gap-1.5">
                {(
                  [
                    { id: 'top-left', label: 'Top Left' },
                    { id: 'top-center', label: 'Top Center' },
                    { id: 'bottom-left', label: 'Bottom Left' },
                    { id: 'bottom-center', label: 'Bottom Center' },
                  ] as const
                ).map((pos) => {
                  const active = (overlay.position || 'top-left') === pos.id;
                  return (
                    <button
                      key={pos.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => patchOverlay({ position: pos.id })}
                      className={`h-7 rounded-[6px] text-[11.5px] font-medium cursor-pointer ${
                        active
                          ? 'bg-[var(--ink-12)] text-[var(--ink-1)]'
                          : 'bg-[var(--ink-3)] text-[var(--ink-11)] hover:text-[var(--ink-12)]'
                      }`}
                    >
                      {pos.label}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="space-y-1">
              <label className="text-[11.5px] font-medium text-[var(--ink-11)]">Font Family</label>
              <select
                value={overlay.fontFamily || 'Plus Jakarta Sans'}
                onChange={(e) => patchOverlay({ fontFamily: e.target.value })}
                className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12.5px]"
              >
                {FONT_OPTIONS.map((f) => (
                  <option key={f} value={f}>
                    {f}
                  </option>
                ))}
              </select>
            </div>

            <div className="grid grid-cols-2 gap-2 pt-1">
              <label className="space-y-1 block">
                <span className="text-[11px] text-[var(--ink-11)]">Title Color</span>
                <input
                  type="text"
                  value={overlay.titleColor || ''}
                  onChange={(e) => patchOverlay({ titleColor: e.target.value })}
                  placeholder="Auto"
                  className="tactile-well w-full h-7 px-2 rounded-[5px] text-[12px] font-mono"
                />
              </label>
              <label className="space-y-1 block">
                <span className="text-[11px] text-[var(--ink-11)]">Subtitle Color</span>
                <input
                  type="text"
                  value={overlay.subtitleColor || ''}
                  onChange={(e) => patchOverlay({ subtitleColor: e.target.value })}
                  placeholder="Auto"
                  className="tactile-well w-full h-7 px-2 rounded-[5px] text-[12px] font-mono"
                />
              </label>
              <label className="space-y-1 block">
                <span className="text-[11px] text-[var(--ink-11)]">Badge Text</span>
                <input
                  type="text"
                  value={overlay.badgeColor || ''}
                  onChange={(e) => patchOverlay({ badgeColor: e.target.value })}
                  placeholder="#FFFFFF"
                  className="tactile-well w-full h-7 px-2 rounded-[5px] text-[12px] font-mono"
                />
              </label>
              <label className="space-y-1 block">
                <span className="text-[11px] text-[var(--ink-11)]">Badge Fill</span>
                <input
                  type="text"
                  value={overlay.badgeBg || ''}
                  onChange={(e) => patchOverlay({ badgeBg: e.target.value })}
                  placeholder="Auto"
                  className="tactile-well w-full h-7 px-2 rounded-[5px] text-[12px] font-mono"
                />
              </label>
            </div>
          </section>
        )}

        {activeTab === 'export' && (
          <>
            <section className="space-y-3">
              <div className="space-y-1">
                <div className="flex items-center justify-between gap-2">
                  <label
                    htmlFor="canvas-preset-select"
                    className="block text-[12.5px] font-medium text-[var(--ink-12)]"
                  >
                    Canvas Preset
                  </label>
                  <button
                    type="button"
                    onClick={() =>
                      onUpdateScene((prev) => ({
                        ...prev,
                        preset: 'dribbble',
                        width: undefined,
                        height: undefined,
                        scale: 1,
                      }))
                    }
                    className="tactile-btn h-6 px-2 rounded-[5px] text-[11px] inline-flex items-center gap-1 cursor-pointer"
                  >
                    <RotateCcw className="w-3 h-3" />
                    Reset Size
                  </button>
                </div>
                <select
                  id="canvas-preset-select"
                  aria-label="Canvas preset"
                  value={effectivePreset}
                  onChange={(e) => {
                    const preset = e.target.value as CanvasPreset;
                    const found = CANVAS_PRESETS.find((p) => p.id === preset);
                    onUpdateScene((prev) => ({
                      ...prev,
                      preset,
                      width: preset === 'custom' ? prev.width || found?.width || 1600 : undefined,
                      height: preset === 'custom' ? prev.height || found?.height || 1200 : undefined,
                    }));
                  }}
                  className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12.5px]"
                >
                  {CANVAS_PRESETS.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.label}
                    </option>
                  ))}
                </select>
              </div>

              {effectivePreset === 'custom' && (
                <div className="grid grid-cols-2 gap-2">
                  <label className="space-y-1 block">
                    <span className="text-[11px] text-[var(--ink-11)]">Width (px)</span>
                    <input
                      type="number"
                      min={64}
                      max={8192}
                      value={widthDraft.draft}
                      onChange={(e) => widthDraft.onChange(e.target.value)}
                      onBlur={widthDraft.onBlur}
                      onKeyDown={widthDraft.onKeyDown}
                      className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12px] font-mono"
                    />
                  </label>
                  <label className="space-y-1 block">
                    <span className="text-[11px] text-[var(--ink-11)]">Height (px)</span>
                    <input
                      type="number"
                      min={64}
                      max={8192}
                      value={heightDraft.draft}
                      onChange={(e) => heightDraft.onChange(e.target.value)}
                      onBlur={heightDraft.onBlur}
                      onKeyDown={heightDraft.onKeyDown}
                      className="tactile-well w-full h-8 px-2.5 rounded-[6px] text-[12px] font-mono"
                    />
                  </label>
                </div>
              )}

              <div className="space-y-1.5">
                <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                  <span>Output Format</span>
                  <span className="font-mono tabular-nums">
                    {dims.width}×{dims.height}
                  </span>
                </div>
                <div className="grid grid-cols-4 gap-1 p-0.5 rounded-[7px] bg-[var(--ink-3)]">
                  {(['png', 'jpg', 'webp', 'svg'] as const).map((fmt) => {
                    const active = exportFormat === fmt;
                    return (
                      <button
                        key={fmt}
                        type="button"
                        aria-pressed={active}
                        onClick={() => onExportFormatChange(fmt)}
                        className={`h-7 rounded-[5px] text-[11.5px] font-medium uppercase cursor-pointer ${
                          active
                            ? 'bg-[var(--surface-top)] text-[var(--ink-12)] shadow-xs'
                            : 'text-[var(--ink-11)]'
                        }`}
                      >
                        {fmt}
                      </button>
                    );
                  })}
                </div>
              </div>

              {(exportFormat === 'jpg' || exportFormat === 'webp') && (
                <div className="space-y-1">
                  <div className="flex justify-between text-[11.5px] text-[var(--ink-11)]">
                    <span>Quality</span>
                    <span className="font-mono tabular-nums">{exportQuality}%</span>
                  </div>
                  <input
                    type="range"
                    min={10}
                    max={100}
                    value={exportQuality}
                    onChange={(e) => onExportQualityChange(Number(e.target.value))}
                    className="w-full accent-[var(--ink-12)]"
                  />
                </div>
              )}

              <button
                type="button"
                disabled={exporting}
                onClick={() => void Promise.resolve(onExport()).catch(() => {})}
                className="tactile-primary w-full h-9 rounded-[7px] text-[13px] font-medium inline-flex items-center justify-center gap-2 cursor-pointer disabled:opacity-60"
              >
                {exporting ? (
                  <Loader2 className="w-4 h-4 animate-spin" />
                ) : (
                  <Download className="w-4 h-4" />
                )}
                {exporting ? 'Rendering Cover…' : 'Export & Download'}
              </button>

              {exportStatus && (
                <div className="text-[11.5px] text-[var(--ink-11)] bg-[var(--ink-2)] rounded-[6px] px-2.5 py-2 shadow-[0_0_0_1px_rgb(33_32_28/0.06)]">
                  {exportStatus}
                </div>
              )}
            </section>

            {/* Saved Presets */}
            <section className="space-y-2.5 pt-3 border-t border-[var(--ink-6)]">
              <h3 className="text-[12.5px] font-medium text-[var(--ink-12)]">Saved Presets</h3>

              <div className="flex gap-1.5">
                <input
                  type="text"
                  value={presetName}
                  onChange={(e) => setPresetName(e.target.value)}
                  placeholder="Preset name…"
                  className="tactile-well flex-1 h-8 px-2.5 rounded-[6px] text-[12px]"
                />
                <button
                  type="button"
                  disabled={!presetName.trim() || savingPreset}
                  onClick={() => void handleSavePresetClick()}
                  className="tactile-btn h-8 px-2.5 rounded-[6px] text-[12px] font-medium inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                >
                  <BookmarkPlus className="w-3.5 h-3.5" />
                  Save
                </button>
              </div>

              {effectivePresetError && (
                <div
                  role="alert"
                  className="px-2.5 py-2 rounded-[6px] bg-red-50 border border-red-200 text-red-800 text-[11.5px] flex items-start justify-between gap-2"
                >
                  <span className="leading-snug">{effectivePresetError}</span>
                  <button
                    type="button"
                    aria-label="Dismiss preset error"
                    onClick={() => {
                      setLocalPresetError(null);
                      onClearPresetError?.();
                    }}
                    className="shrink-0 text-red-600 hover:text-red-900 cursor-pointer"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </div>
              )}

              {presets.length === 0 ? (
                <div className="text-[11.5px] text-[var(--ink-10)] py-2">
                  No saved presets yet. Save your current layout & backdrop for reuse.
                </div>
              ) : (
                <div className="space-y-1.5">
                  {presets.map((p) => (
                    <div
                      key={p.id}
                      className="flex items-center justify-between gap-2 px-2.5 py-2 rounded-[7px] bg-[var(--surface-top)] shadow-[0_0_0_1px_rgb(33_32_28/0.08)]"
                    >
                      <button
                        type="button"
                        onClick={() => onLoadPreset(p)}
                        className="flex-1 text-left min-w-0 cursor-pointer"
                      >
                        <div className="text-[12px] font-medium text-[var(--ink-12)] truncate">
                          {p.name}
                        </div>
                        <div className="text-[10.5px] font-mono text-[var(--ink-10)] truncate">
                          {p.scene.templateId} · {resolveCanvasPreset(p.scene)}
                        </div>
                      </button>
                      <button
                        type="button"
                        aria-label={`Delete preset ${p.name}`}
                        disabled={deletingPresetId === p.id}
                        onClick={() => void handleDeletePresetClick(p.id)}
                        className="w-7 h-7 rounded-[5px] inline-flex items-center justify-center text-[var(--ink-10)] hover:bg-red-50 hover:text-red-700 cursor-pointer disabled:opacity-50"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </>
        )}
      </div>
    </aside>
  );
}
