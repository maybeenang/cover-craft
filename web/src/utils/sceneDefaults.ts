import type {
  CanvasPreset,
  ResolvedSlot,
  SceneConfig,
  TemplateSummary,
} from '../types/scene';

export interface CanvasPresetOption {
  id: CanvasPreset;
  label: string;
  shortLabel: string;
  width: number;
  height: number;
}

export const CANVAS_PRESETS: CanvasPresetOption[] = [
  { id: 'dribbble', label: 'Dribbble (1600×1200)', shortLabel: 'Dribbble 4:3', width: 1600, height: 1200 },
  { id: 'dribbble-2x', label: 'Dribbble 2x (3200×2400)', shortLabel: 'Dribbble 2x', width: 3200, height: 2400 },
  { id: 'behance', label: 'Behance (1400×1050)', shortLabel: 'Behance', width: 1400, height: 1050 },
  { id: 'behance-wide', label: 'Behance Wide (1920×1080)', shortLabel: '16:9 HD', width: 1920, height: 1080 },
  { id: 'og', label: 'OG Social (1200×630)', shortLabel: 'OpenGraph', width: 1200, height: 630 },
  { id: 'square', label: 'Square (1080×1080)', shortLabel: 'Square 1:1', width: 1080, height: 1080 },
  { id: 'custom', label: 'Custom Dimensions', shortLabel: 'Custom', width: 1600, height: 1200 },
];

export interface GradientSwatch {
  name: string;
  type: 'linear' | 'radial' | 'mesh';
  colors: string[];
  angle?: number;
}

export const CURATED_GRADIENTS: GradientSwatch[] = [
  { name: 'Iris Bloom', type: 'linear', colors: ['#EEF2FF', '#F5D0FE'], angle: 135 },
  { name: 'Indigo Dusk', type: 'linear', colors: ['#4F46E5', '#EC4899'], angle: 135 },
  { name: 'Midnight Slate', type: 'linear', colors: ['#0F172A', '#312E81'], angle: 145 },
  { name: 'Ocean Glass', type: 'linear', colors: ['#E0F2FE', '#C7D2FE'], angle: 135 },
  { name: 'Emerald Signal', type: 'linear', colors: ['#064E3B', '#10B981'], angle: 135 },
  { name: 'Amber Coral', type: 'linear', colors: ['#FB7185', '#FBBF24'], angle: 130 },
  { name: 'Warm Sand', type: 'linear', colors: ['#FAF9F6', '#E7E5E4'], angle: 180 },
  { name: 'Aurora Mesh', type: 'mesh', colors: ['#0F172A', '#4F46E5', '#EC4899', '#06B6D4'] },
];

export const CURATED_SOLIDS: Array<{ name: string; color: string }> = [
  { name: 'Studio Gray', color: '#EEEEEE' },
  { name: 'Pure White', color: '#FFFFFF' },
  { name: 'Cool Slate', color: '#F1F5F9' },
  { name: 'Warm Sand', color: '#F5F5F4' },
  { name: 'Deep Navy', color: '#0F172A' },
  { name: 'Carbon', color: '#111110' },
];

export const FONT_OPTIONS: string[] = [
  'Plus Jakarta Sans',
  'Inter',
  'JetBrains Mono',
];

export function createDefaultScene(templateId = 'desktop_001'): SceneConfig {
  return {
    templateId,
    preset: 'dribbble',
    scale: 1,
    autoFill: 'cycle',
    images: [],
    slots: {},
    background: {
      type: 'solid',
      color: '#EEEEEE',
      colors: ['#EEF2FF', '#F5D0FE'],
      angle: 135,
      pattern: 'none',
      patternOpacity: 0.12,
    },
    frame: {
      type: 'none',
      shadow: '',
      radius: 0,
      browserTitle: '',
      browserUrl: '',
      glassOpacity: 0.28,
      bezelColor: '',
    },
    overlay: {
      badge: '',
      title: '',
      subtitle: '',
      logo: '',
      logoText: '',
      position: 'top-left',
      fontFamily: 'Plus Jakarta Sans',
    },
  };
}

export function resolveCanvasPreset(
  scene: Pick<SceneConfig, 'preset' | 'width' | 'height'>,
): CanvasPreset {
  return scene.preset || (scene.width || scene.height ? 'custom' : 'dribbble');
}

export function resolveCanvasDimensions(scene: SceneConfig): { width: number; height: number } {
  const preset = resolveCanvasPreset(scene);
  const scale = scene.scale && scene.scale > 0 ? scene.scale : 1;

  let baseW = 1600;
  let baseH = 1200;

  if (preset === 'custom') {
    baseW = clampInt(scene.width || 1600, 64, 8192);
    baseH = clampInt(scene.height || 1200, 64, 8192);
  } else {
    const found = CANVAS_PRESETS.find((p) => p.id === preset);
    if (found) {
      baseW = found.width;
      baseH = found.height;
    }
  }

  return {
    width: clampInt(Math.round(baseW * scale), 64, 8192),
    height: clampInt(Math.round(baseH * scale), 64, 8192),
  };
}

export function resolveSceneSlots(
  template: Pick<TemplateSummary, 'slots'>,
  scene: SceneConfig,
): ResolvedSlot[] {
  const slots = template.slots;
  const n = slots.length;
  if (n === 0) return [];

  const autoFill = scene.autoFill || 'cycle';
  const images = scene.images || [];
  const overrides = scene.slots || {};

  const priorityOrder = Array.from({ length: n }, (_, i) => i).sort((a, b) => {
    const ha = slots[a].hero;
    const hb = slots[b].hero;
    if ((ha > 0) !== (hb > 0)) return ha > 0 ? -1 : 1;
    if (ha !== hb) return ha - hb;
    return a - b;
  });

  const assignedSources = new Array<string>(n).fill('');
  let imgIdx = 0;

  for (const idx of priorityOrder) {
    const spec = slots[idx];
    const ov = overrides[spec.id];
    const visible = ov?.visible !== undefined ? ov.visible : true;
    if (ov?.source) {
      assignedSources[idx] = ov.source;
      continue;
    }
    if (!visible || images.length === 0) continue;
    if (imgIdx < images.length) {
      assignedSources[idx] = images[imgIdx];
      imgIdx++;
    } else if (autoFill !== 'blank') {
      assignedSources[idx] = images[imgIdx % images.length];
      imgIdx++;
    }
  }

  const items = slots.map((spec, origIdx) => {
    const ov = overrides[spec.id] || {};
    const visible = ov.visible !== undefined ? ov.visible : true;
    const scale = ov.scale && ov.scale > 0 ? ov.scale : 1;
    const imageScale = ov.imageScale && ov.imageScale > 0 ? ov.imageScale : 1;
    let radius = spec.radius;
    if (scene.frame?.radius && scene.frame.radius > 0) radius = scene.frame.radius;
    if (ov.radius && ov.radius > 0) radius = ov.radius;
    const opacity = spec.opacity > 0 ? spec.opacity : 1;
    const imageFit = ov.imageFit || 'cover';
    const frameType = ov.frameOverride || scene.frame?.type || 'none';

    return {
      origIdx,
      slot: {
        id: spec.id,
        source: assignedSources[origIdx] || undefined,
        x: spec.x + (ov.offsetX || 0),
        y: spec.y + (ov.offsetY || 0),
        width: spec.width,
        height: spec.height,
        rotation: spec.rotation + (ov.rotation || 0),
        radius,
        opacity,
        zIndex: spec.zIndex,
        hero: spec.hero,
        shadow: spec.shadow,
        scale,
        imageScale,
        imageFit,
        panX: ov.panX || 0,
        panY: ov.panY || 0,
        frameType,
        visible,
      } satisfies ResolvedSlot,
    };
  });

  items.sort((a, b) => {
    if (a.slot.zIndex !== b.slot.zIndex) return a.slot.zIndex - b.slot.zIndex;
    return a.origIdx - b.origIdx;
  });

  return items.map((it) => it.slot);
}

export function normalizeSceneForApi(scene: SceneConfig): SceneConfig {
  return scene;
}

/**
 * Collects all active image sources from a scene (explicit slot sources ordered by
 * hero priority followed by the media pool), deduplicated in deterministic order so
 * switching templates or resetting parameters preserves uploaded screenshots.
 */
export function collectPersistentImages(
  template: TemplateSummary | null | undefined,
  scene: SceneConfig,
): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  const add = (src?: string) => {
    const trimmed = src?.trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    out.push(trimmed);
  };

  const slots = template?.slots || [];
  const priorityIndices = slots
    .map((_, idx) => idx)
    .sort((a, b) => {
      const ha = slots[a].hero;
      const hb = slots[b].hero;
      if ((ha > 0) !== (hb > 0)) return ha > 0 ? -1 : 1;
      if (ha !== hb) return ha - hb;
      return a - b;
    });

  for (const idx of priorityIndices) {
    const slotId = slots[idx].id;
    add(scene.slots?.[slotId]?.source);
  }
  for (const ov of Object.values(scene.slots || {})) {
    add(ov?.source);
  }
  for (const img of scene.images || []) {
    add(img);
  }
  return out;
}

function clampInt(v: number, min: number, max: number): number {
  if (!Number.isFinite(v)) return min;
  return Math.max(min, Math.min(max, Math.round(v)));
}
