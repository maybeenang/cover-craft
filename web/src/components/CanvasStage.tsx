import { useEffect, useMemo, useRef, useState } from 'react';
import { Loader2, RotateCcw, Upload } from 'lucide-react';
import type { SceneConfig, TemplateSummary } from '../types/scene';
import { resolveCanvasDimensions, resolveSceneSlots } from '../utils/sceneDefaults';

export interface CanvasStageProps {
  template: TemplateSummary | null;
  scene: SceneConfig;
  previewSvg: string;
  previewLoading: boolean;
  previewError: string | null;
  selectedSlotId: string | null;
  onSelectSlot: (slotId: string) => void;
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
  const stageRef = useRef<HTMLDivElement | null>(null);

  const canvasDims = useMemo(() => resolveCanvasDimensions(scene), [scene]);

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

    const onUp = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
    };

    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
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
      void onUploadImageFiles(files);
    }
  };

  const selectedOverride = selectedSlotId ? scene.slots?.[selectedSlotId] : undefined;
  const hasOffset = Boolean(selectedOverride?.offsetX || selectedOverride?.offsetY);

  const stageSizeStyle = useMemo(() => {
    if (zoom === 'fit') {
      return {
        aspectRatio: `${canvasDims.width} / ${canvasDims.height}`,
        width: 'min(100%, 960px)',
        maxHeight: 'calc(100vh - 156px)',
      };
    }
    return {
      width: `${Math.round(canvasDims.width * zoom)}px`,
      height: `${Math.round(canvasDims.height * zoom)}px`,
    };
  }, [zoom, canvasDims]);

  return (
    <main
      aria-label="Canvas Stage"
      onDragOver={handleStageDragOver}
      onDragLeave={handleStageDragLeave}
      onDrop={handleStageDrop}
      className="flex-1 min-w-0 h-full relative studio-mat flex flex-col overflow-hidden"
    >
      <div
        className={`flex-1 overflow-auto flex items-center justify-center p-6 ${
          zoom === 'fit' ? '' : 'items-start'
        }`}
      >
        <div
          ref={stageRef}
          style={stageSizeStyle}
          className={`relative mx-auto rounded-[10px] overflow-hidden bg-white shadow-[0_0_0_1px_rgb(33_32_28/0.09),0_12px_28px_-8px_rgb(33_32_28/0.18)] transition-shadow ${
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
            <div className="w-full h-full min-h-[280px] flex flex-col items-center justify-center gap-2 text-[var(--ink-10)]">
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
                      void onUploadImageFiles(files, slot.id);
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

        <div className="pointer-events-auto flex items-center gap-2">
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
