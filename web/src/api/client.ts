import type {
  AssetInfo,
  CaptureOptions,
  PaletteResult,
  Preset,
  PresetListResponse,
  RenderRequest,
  RenderResponse,
  SceneConfig,
  Template,
  TemplateListResponse,
} from '../types/scene';

export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

async function parseErrorMessage(res: Response): Promise<string> {
  const fallback = `Request failed (${res.status})`;
  try {
    const text = await res.text();
    if (!text) return fallback;
    try {
      const parsed = JSON.parse(text) as { error?: string; message?: string };
      return parsed.error || parsed.message || text;
    } catch {
      return text;
    }
  } catch {
    return fallback;
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) {
    throw new ApiError(res.status, await parseErrorMessage(res));
  }
  return (await res.json()) as T;
}

export async function listTemplates(
  params?: { category?: string; minSlots?: number; maxSlots?: number; q?: string },
  signal?: AbortSignal,
): Promise<TemplateListResponse> {
  const qs = new URLSearchParams();
  if (params?.category && params.category !== 'all') qs.set('category', params.category);
  if (params?.minSlots && params.minSlots > 0) qs.set('min_slots', String(params.minSlots));
  if (params?.maxSlots && params.maxSlots > 0) qs.set('max_slots', String(params.maxSlots));
  if (params?.q?.trim()) qs.set('q', params.q.trim());

  const query = qs.toString();
  return requestJSON<TemplateListResponse>(query ? `/api/templates?${query}` : '/api/templates', { signal });
}

export async function getTemplate(id: string, signal?: AbortSignal): Promise<Template> {
  return requestJSON<Template>(`/api/templates/${encodeURIComponent(id)}`, { signal });
}

export async function uploadAssetFile(
  file: File | Blob,
  filename = 'image.png',
  signal?: AbortSignal,
): Promise<AssetInfo> {
  const form = new FormData();
  form.append('file', file, filename);
  return requestJSON<AssetInfo>('/api/assets', {
    method: 'POST',
    body: form,
    signal,
  });
}

export async function uploadAssetSource(source: string, signal?: AbortSignal): Promise<AssetInfo> {
  return requestJSON<AssetInfo>('/api/assets', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ source }),
    signal,
  });
}

export async function previewScene(scene: SceneConfig, signal?: AbortSignal): Promise<string> {
  const res = await fetch('/api/preview', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(scene),
    signal,
  });
  if (!res.ok) {
    throw new ApiError(res.status, await parseErrorMessage(res));
  }
  return res.text();
}

export async function renderScene(req: RenderRequest, signal?: AbortSignal): Promise<RenderResponse> {
  return requestJSON<RenderResponse>('/api/render', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
    signal,
  });
}

export async function renderSceneRaw(
  req: RenderRequest,
  signal?: AbortSignal,
): Promise<{ blob: Blob; filename: string; mimeType: string }> {
  const res = await fetch('/api/render?raw=1', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...req, raw: true }),
    signal,
  });
  if (!res.ok) {
    throw new ApiError(res.status, await parseErrorMessage(res));
  }
  const blob = await res.blob();
  const disp = res.headers?.get?.('Content-Disposition') || '';
  const match = disp.match(/filename="?([^"]+)"?/i);
  const format = req.format || 'png';
  const filename = match?.[1] || `${req.scene.templateId || 'cover'}.${format}`;
  const mimeType = res.headers?.get?.('Content-Type') || blob.type || 'application/octet-stream';
  return { blob, filename, mimeType };
}

export async function captureUrl(opts: CaptureOptions, signal?: AbortSignal): Promise<AssetInfo> {
  return requestJSON<AssetInfo>('/api/capture', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(opts),
    signal,
  });
}

export async function extractPalette(source: string, signal?: AbortSignal): Promise<PaletteResult> {
  return requestJSON<PaletteResult>('/api/palette', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ source }),
    signal,
  });
}

export async function listPresets(signal?: AbortSignal): Promise<PresetListResponse> {
  return requestJSON<PresetListResponse>('/api/presets', { signal });
}

export async function savePreset(
  input: { id?: string; name: string; scene: SceneConfig },
  signal?: AbortSignal,
): Promise<Preset> {
  return requestJSON<Preset>('/api/presets', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
    signal,
  });
}

export async function getPreset(id: string, signal?: AbortSignal): Promise<Preset> {
  return requestJSON<Preset>(`/api/presets/${encodeURIComponent(id)}`, { signal });
}

export async function deletePreset(
  id: string,
  signal?: AbortSignal,
): Promise<{ deleted: boolean; id: string }> {
  return requestJSON<{ deleted: boolean; id: string }>(`/api/presets/${encodeURIComponent(id)}`, {
    method: 'DELETE',
    signal,
  });
}
