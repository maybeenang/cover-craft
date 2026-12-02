import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Loader2, RotateCcw, Upload } from 'lucide-react';
import type { SceneConfig, TemplateSummary } from '../types/scene';
import { resolveCanvasDimensions, resolveSceneSlots } from '../utils/sceneDefaults';

const STAGE_PADDING = 48; // Matches p-6 (24px per side) on the inner stage wrapper.

export interface CanvasStageProps {
  template: TemplateSummary | null;
  scene: SceneConfig;
  previewSvg: string;
  previewLoading: boolean;
  previewError: string | null;
  selectedSlotId: string | null;
  onSelectSlot: (slotId: string | null) => void;
  onSlotOffsetChange: (slotId: string, offsetX: number, offsetY: number) => void;
  onUploadImageFiles: (files: File[], targetSlotId?: string) => void | Promise<void>;
}

type ZoomMode = 'fit' | 0.5 | 1;

export function CanvasStage({
  template,
  scene,
  previewSvg,
  previewLoading,
  previewError,
  selectedSlotId,
  onSelectSlot,
  onSlotOffsetChange,
  onUploadImageFiles,
}: CanvasStageProps) {
  const [zoom, setZoom] = useState<ZoomMode>('fit');
  const [dragOverStage, setDragOverStage] = useState(false);
  const [dragOverSlotId, setDragOverSlotId] = useState<string | null>(null);
  const [svgSrc, setSvgSrc] = useState<string>('');
  const [viewportSize, setViewportSize] = useState<{ width: number; height: number } | null>(null);
  const viewportRef = useRef<HTMLDivElement | null>(null);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const dragCleanupRef = useRef<(() => void) | null>(null);

  const canvasDims = useMemo(() => resolveCanvasDimensions(scene), [scene]);

  useLayoutEffect(() => {
    const el = viewportRef.current;
    if (!el) return;

    const measure = () => {
      const w = el.clientWidth;
      const h = el.clientHeight;
      if (w > 0 && h > 0) {
        setViewportSize((prev) =>
          prev && prev.width === w && prev.height === h ? prev : { width: w, height: h },
        );
      }
    };

    measure();

    if (typeof ResizeObserver !== 'undefined') {
      const observer = new ResizeObserver((entries) => {
        const entry = entries[0];
        if (entry && entry.contentRect.width > 0 && entry.contentRect.height > 0) {
          const w = Math.round(entry.contentRect.width);
          const h = Math.round(entry.contentRect.height);
          setViewportSize((prev) =>
            prev && prev.width === w && prev.height === h ? prev : { width: w, height: h },
          );
          return;
        }
        measure();
      });
      observer.observe(el);
      return () => observer.disconnect();
    }

    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, [zoom]);

  useEffect(() => {
    return () => {
      dragCleanupRef.current?.();
      dragCleanupRef.current = null;
    };
  }, []);

  const resolvedSlots = useMemo(() => {
    if (!template) return [];
    return resolveSceneSlots(template, scene).filter((s) => s.visible);
  }, [template, scene]);

  const stageTransform = useMemo(() => {
    if (!template) {
      return { fitScale: 1, stageX: 0, stageY: 0 };
    }
    const fitScale = Math.min(canvasDims.width / template.width, canvasDims.height / template.height);
    const stageX = (canvasDims.width - template.width * fitScale) * 0.5;
    const stageY = (canvasDims.height - template.height * fitScale) * 0.5;
    return { fitScale, stageX, stageY };
  }, [template, canvasDims]);

  useEffect(() => {
    if (!previewSvg) {
      setSvgSrc('');
      return;
    }

    if (typeof URL !== 'undefined' && typeof URL.createObjectURL === 'function') {
      const blob = new Blob([previewSvg], { type: 'image/svg+xml' });
      const url = URL.createObjectURL(blob);
      setSvgSrc(url);
      return () => {
        if (typeof URL.revokeObjectURL === 'function') {
          URL.revokeObjectURL(url);
        }
      };
    }

    setSvgSrc(`data:image/svg+xml;charset=utf-8,${encodeURIComponent(previewSvg)}`);
    return undefined;
  }, [previewSvg]);

  const handleSlotPointerDown = (
    e: React.PointerEvent<HTMLButtonElement>,
    slotId: string,
  ) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    onSelectSlot(slotId);

    const stageEl = stageRef.current;
    if (!stageEl || !template) return;

    const rect = stageEl.getBoundingClientRect();
    if (rect.width <= 0) return;

    const currentOv = scene.slots?.[slotId];
    const startOffsetX = currentOv?.offsetX || 0;
    const startOffsetY = currentOv?.offsetY || 0;
    const startX = e.clientX;
    const startY = e.clientY;
    const pxPerTemplateUnit = (rect.width / canvasDims.width) * stageTransform.fitScale;
    let moved = false;

    const onMove = (moveEvent: PointerEvent) => {
      const dx = moveEvent.clientX - startX;
      const dy = moveEvent.clientY - startY;
      if (!moved && Math.hypot(dx, dy) < 3) return;
      moved = true;
      if (pxPerTemplateUnit <= 0) return;
      const nextX = Math.round(startOffsetX + dx / pxPerTemplateUnit);
      const nextY = Math.round(startOffsetY + dy / pxPerTemplateUnit);
      onSlotOffsetChange(slotId, nextX, nextY);
    };

    dragCleanupRef.current?.();
    dragCleanupRef.current = null;

    const onCleanup = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onCleanup);
      window.removeEventListener('pointercancel', onCleanup);
      if (dragCleanupRef.current === onCleanup) {
        dragCleanupRef.current = null;
      }
    };

    dragCleanupRef.current = onCleanup;
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onCleanup);
    window.addEventListener('pointercancel', onCleanup);
  };

  const extractImageFiles = (dt: DataTransfer | null): File[] => {
    if (!dt?.files?.length) return [];
    return Array.from(dt.files).filter((f) => f.type.startsWith('image/'));
  };

  const handleStageDragOver = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
    setDragOverStage(true);
  };

  const handleStageDragLeave = (e: React.DragEvent<HTMLDivElement>) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
      setDragOverStage(false);
      setDragOverSlotId(null);
    }
  };

  const handleStageDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragOverStage(false);
    setDragOverSlotId(null);
    const files = extractImageFiles(e.dataTransfer);
    if (files.length > 0) {
      void Promise.resolve(onUploadImageFiles(files)).catch(() => {
        // Upload errors are surfaced by the parent state handler.
      });
    }
  };

  const selectedOverride = selectedSlotId ? scene.slots?.[selectedSlotId] : undefined;
  const hasOffset = Boolean(selectedOverride?.offsetX || selectedOverride?.offsetY);

  const stageSizeStyle = useMemo(() => {
    if (zoom === 'fit') {
      const rawW = viewportSize
        ? viewportSize.width
        : typeof window !== 'undefined'
          ? Math.max(320, window.innerWidth - 640)
          : 960;
      const rawH = viewportSize
        ? viewportSize.height
        : typeof window !== 'undefined'
          ? Math.max(240, window.innerHeight - 112)
          : 720;
      const availW = Math.max(1, rawW - STAGE_PADDING);
      const availH = Math.max(1, rawH - STAGE_PADDING);
      const scale = Math.min(availW / canvasDims.width, availH / canvasDims.height, 1);
      return {
        width: `${Math.max(1, Math.floor(canvasDims.width * scale))}px`,
        height: `${Math.max(1, Math.floor(canvasDims.height * scale))}px`,
      };
    }
    return {
      width: `${Math.round(canvasDims.width * zoom)}px`,
      height: `${Math.round(canvasDims.height * zoom)}px`,
    };
  }, [zoom, canvasDims, viewportSize]);

  return (
    <main
      aria-label="Canvas Stage"
      onDragOver={handleStageDragOver}
      onDragLeave={handleStageDragLeave}
      onDrop={handleStageDrop}
      className="flex-1 min-w-0 h-full relative studio-mat flex flex-col overflow-hidden"
    >
      <div
        ref={viewportRef}
        onClick={() => onSelectSlot(null)}
        className="flex-1 overflow-auto flex"
      >
        <div className="m-auto p-6 shrink-0">
          <div
            ref={stageRef}
            data-testid="canvas-stage-frame"
            style={stageSizeStyle}
            className={`relative rounded-[10px] overflow-hidden bg-white shadow-[0_0_0_1px_rgb(33_32_28/0.09),0_12px_28px_-8px_rgb(33_32_28/0.18)] transition-shadow ${
              dragOverStage && !dragOverSlotId ? 'ring-2 ring-indigo-500 ring-offset-2' : ''
            }`}
          >
            {svgSrc ? (
              <img
                src={svgSrc}
                alt="Cover preview"
                draggable={false}
                className="w-full h-full object-contain block select-none pointer-events-none"
              />
            ) : (
              <div className="w-full h-full flex flex-col items-center justify-center gap-2 text-[var(--ink-10)]">
                <Upload className="w-5 h-5" strokeWidth={1.5} />
                <span className="text-[12.5px]">Rendering live preview…</span>
              </div>
            )}

          {/* Interactive transparent slot hitboxes */}
          <div className="absolute inset-0">
            {resolvedSlots.map((slot) => {
              const cx = stageTransform.stageX + (slot.x + slot.width * 0.5) * stageTransform.fitScale;
              const cy = stageTransform.stageY + (slot.y + slot.height * 0.5) * stageTransform.fitScale;
              const sw = slot.width * stageTransform.fitScale * slot.scale;
              const sh = slot.height * stageTransform.fitScale * slot.scale;

              const leftPct = ((cx - sw * 0.5) / canvasDims.width) * 100;
              const topPct = ((cy - sh * 0.5) / canvasDims.height) * 100;
              const widthPct = (sw / canvasDims.width) * 100;
              const heightPct = (sh / canvasDims.height) * 100;

              const isSelected = slot.id === selectedSlotId;
              const isDropTarget = dragOverSlotId === slot.id;

              return (
                <button
                  key={slot.id}
                  type="button"
                  data-slot-hitbox="true"
                  aria-label={`Select slot ${slot.id}`}
                  aria-pressed={isSelected}
                  onClick={(e) => {
                    e.stopPropagation();
                    onSelectSlot(slot.id);
                  }}
                  onPointerDown={(e) => handleSlotPointerDown(e, slot.id)}
                  onDragOver={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    setDragOverSlotId(slot.id);
                  }}
                  onDragLeave={(e) => {
                    e.stopPropagation();
                    if (dragOverSlotId === slot.id) setDragOverSlotId(null);
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    setDragOverStage(false);
                    setDragOverSlotId(null);
                    const files = extractImageFiles(e.dataTransfer);
                    if (files.length > 0) {
                      void Promise.resolve(onUploadImageFiles(files, slot.id)).catch(() => {
                        // Upload errors are surfaced by the parent state handler.
                      });
                    }
                  }}
                  style={{
                    left: `${leftPct}%`,
                    top: `${topPct}%`,
                    width: `${widthPct}%`,
                    height: `${heightPct}%`,
                    transform: slot.rotation ? `rotate(${slot.rotation}deg)` : undefined,
                    transformOrigin: 'center center',
                    zIndex: slot.zIndex + (isSelected ? 50 : 10),
                  }}
                  className={`group absolute rounded-[6px] cursor-grab active:cursor-grabbing focus:outline-none transition-colors ${
                    isDropTarget
                      ? 'ring-2 ring-indigo-500 bg-indigo-500/15'
                      : isSelected
                        ? 'ring-2 ring-indigo-500/90 bg-indigo-500/[0.03]'
                        : 'hover:ring-1 hover:ring-indigo-400/70'
                  }`}
                >
                  {(isSelected || isDropTarget) && (
                    <span className="pointer-events-none absolute top-1.5 left-1.5 px-1.5 py-0.5 rounded-[4px] bg-[var(--ink-12)]/90 text-[var(--ink-1)] text-[10.5px] font-medium tracking-tight shadow-sm">
                      {isDropTarget
                        ? `Drop to assign ${slot.id}`
                        : `${slot.id}${slot.hero === 1 ? ' · Hero' : ''}`}
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          {previewError && (
            <div className="absolute bottom-3 left-3 right-3 px-3 py-2 rounded-[7px] bg-red-50/95 border border-red-200 text-red-800 text-[12px] shadow-sm">
              {previewError}
            </div>
          )}
          </div>
        </div>
      </div>

      {/* Bottom floating stage utility bar */}
      <div className="px-4 pb-3 flex items-center justify-between gap-3 pointer-events-none">
        <div className="pointer-events-auto inline-flex items-center gap-2 px-2.5 h-8 rounded-full bg-[var(--surface-top)] shadow-[var(--shadow-button)] text-[11.5px] text-[var(--ink-11)]">
          <span className="font-mono tabular-nums text-[var(--ink-12)]">
            {canvasDims.width} × {canvasDims.height}
          </span>
          <span className="text-[var(--ink-7)]">·</span>
          {previewLoading ? (
            <span className="inline-flex items-center gap-1 text-[var(--ink-10)]">
              <Loader2 className="w-3 h-3 animate-spin" />
              Rendering
            </span>
          ) : (
            <span className="text-[var(--ink-10)]">Drop image or Ctrl+V to paste</span>
          )}
        </div>

        <div data-keep-slot-focus="true" className="pointer-events-auto flex items-center gap-2">
          {selectedSlotId && (
            <button
              type="button"
              onClick={() => onSelectSlot(null)}
              className="tactile-btn h-8 px-2.5 rounded-full text-[11.5px] font-medium inline-flex items-center gap-1 cursor-pointer"
            >
              Unfocus {selectedSlotId}
            </button>
          )}
          {selectedSlotId && hasOffset && (
            <button
              type="button"
              onClick={() => onSlotOffsetChange(selectedSlotId, 0, 0)}
              className="tactile-btn h-8 px-2.5 rounded-full text-[11.5px] font-medium inline-flex items-center gap-1 cursor-pointer"
            >
              <RotateCcw className="w-3 h-3" />
              Reset {selectedSlotId}
            </button>
          )}

          <div
            role="group"
            aria-label="Canvas zoom"
            className="inline-flex items-center p-0.5 rounded-full bg-[var(--surface-top)] shadow-[var(--shadow-button)]"
          >
            {(
              [
                { id: 'fit', label: 'Fit' },
                { id: 0.5, label: '50%' },
                { id: 1, label: '100%' },
              ] as const
            ).map((item) => {
              const active = zoom === item.id;
              return (
                <button
                  key={String(item.id)}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setZoom(item.id)}
                  className={`h-7 px-2.5 rounded-full text-[11.5px] font-medium cursor-pointer transition-colors ${
                    active
                      ? 'bg-[var(--ink-12)] text-[var(--ink-1)]'
                      : 'text-[var(--ink-11)] hover:text-[var(--ink-12)]'
                  }`}
                >
                  {item.label}
                </button>
              );
            })}
          </div>
        </div>
      </div>
    </main>
  );
}
