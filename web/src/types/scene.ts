export interface ShadowSpec {
  preset?: string;
  blur?: number;
  offsetX?: number;
  offsetY?: number;
  opacity?: number;
  color?: string;
}

export interface SlotSpec {
  id: string;
  x: number;
  y: number;
  width: number;
  height: number;
  rotation: number;
  radius: number;
  opacity: number;
  zIndex: number;
  hero: number;
  shadow: ShadowSpec;
}

export interface Template {
  id: string;
  name: string;
  category: string;
  tags: string[];
  width: number;
  height: number;
  slots: SlotSpec[];
}

export interface TemplateSummary {
  id: string;
  name: string;
  category: string;
  slotCount: number;
  tags: string[];
  width: number;
  height: number;
  slots: SlotSpec[];
}

export interface TemplateListResponse {
  templates: TemplateSummary[];
  total: number;
}

export type CanvasPreset =
  | 'dribbble'
  | 'dribbble-2x'
  | 'behance'
  | 'behance-wide'
  | 'og'
  | 'square'
  | 'custom';

export type AutoFillMode = 'cycle' | 'blank';
export type BackgroundType = 'solid' | 'linear' | 'radial' | 'mesh' | 'image';
export type PatternType = 'none' | 'dots' | 'grid' | 'noise';
export type FrameType = 'none' | 'browser' | 'phone' | 'glass';
export type ShadowPreset =
  | ''
  | 'none'
  | 'xs'
  | 'sm'
  | 'md'
  | 'lg'
  | 'xl'
  | '2xl'
  | 'float'
  | 'ambient'
  | 'hard'
  | 'custom';
export type OverlayPosition = 'top-left' | 'top-center' | 'bottom-left' | 'bottom-center';
export type OutputFormat = 'png' | 'jpg' | 'webp' | 'svg';

export interface SlotOverride {
  source?: string;
  offsetX?: number;
  offsetY?: number;
  scale?: number;
  imageScale?: number;
  rotation?: number;
  imageFit?: 'cover' | 'contain' | string;
  panX?: number;
  panY?: number;
  frameOverride?: string;
  radius?: number;
  visible?: boolean;
}

export interface BackgroundConfig {
  type?: BackgroundType | string;
  color?: string;
  colors?: string[];
  angle?: number;
  image?: string;
  blur?: number;
  dim?: number;
  pattern?: PatternType | string;
  patternOpacity?: number;
  patternColor?: string;
}

export interface FrameConfig {
  type?: FrameType | string;
  shadow?: ShadowPreset | string;
  shadowBlur?: number;
  shadowOffsetX?: number;
  shadowOffsetY?: number;
  shadowOpacity?: number;
  shadowColor?: string;
  radius?: number;
  browserTitle?: string;
  browserUrl?: string;
  glassOpacity?: number;
  bezelColor?: string;
}

export interface OverlayConfig {
  badge?: string;
  title?: string;
  subtitle?: string;
  logo?: string;
  logoText?: string;
  position?: OverlayPosition | string;
  fontFamily?: string;
  titleColor?: string;
  subtitleColor?: string;
  badgeColor?: string;
  badgeBg?: string;
}

export interface SceneConfig {
  templateId: string;
  preset?: CanvasPreset;
  width?: number;
  height?: number;
  scale?: number;
  autoFill?: AutoFillMode | string;
  images?: string[];
  slots?: Record<string, SlotOverride>;
  background?: BackgroundConfig;
  frame?: FrameConfig;
  overlay?: OverlayConfig;
}

export interface ResolvedSlot {
  id: string;
  source?: string;
  x: number;
  y: number;
  width: number;
  height: number;
  rotation: number;
  radius: number;
  opacity: number;
  zIndex: number;
  hero: number;
  shadow: ShadowSpec;
  scale: number;
  imageScale: number;
  imageFit: string;
  panX: number;
  panY: number;
  frameType: string;
  visible: boolean;
}

export interface PaletteResult {
  dominant: string;
  palette: string[];
  foreground: string;
  suggestedGradients: string[][];
}

export interface AssetInfo {
  id: string;
  assetUri: string;
  url: string;
  mimeType: string;
  width: number;
  height: number;
}

export interface RenderRequest {
  scene: SceneConfig;
  format?: OutputFormat;
  quality?: number;
  save?: boolean;
  raw?: boolean;
}

export interface RenderResponse {
  filename: string;
  format: string;
  mimeType: string;
  width: number;
  height: number;
  bytes: number;
  url: string;
}

export interface CaptureOptions {
  url: string;
  viewport?: 'desktop' | 'laptop' | 'mobile' | string;
  width?: number;
  height?: number;
  fullPage?: boolean;
  waitMs?: number;
  darkMode?: boolean;
}

export interface Preset {
  id: string;
  name: string;
  createdAt: string;
  updatedAt: string;
  scene: SceneConfig;
}

export interface PresetListResponse {
  presets: Preset[];
  total: number;
}
