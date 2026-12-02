import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Download, Globe, Layers } from 'lucide-react';
import {
  deletePreset,
  extractPalette,
  listPresets,
  listTemplates,
  previewScene,
  renderSceneRaw,
  savePreset,
  uploadAssetFile,
} from './api/client';
import { CanvasStage } from './components/CanvasStage';
import { CaptureUrlModal } from './components/CaptureUrlModal';
import { InspectorPanel, type InspectorTab } from './components/InspectorPanel';
import { SidebarTemplates } from './components/SidebarTemplates';
import type {
  AssetInfo,
  OutputFormat,
  PaletteResult,
  Preset,
  SceneConfig,
  TemplateSummary,
} from './types/scene';
import { createDefaultScene } from './utils/sceneDefaults';

export default function App() {
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [templatesLoading, setTemplatesLoading] = useState(true);
  const [templatesError, setTemplatesError] = useState<string | null>(null);

  const [scene, setScene] = useState<SceneConfig>(() => createDefaultScene('desktop_001'));
  const [selectedSlotId, setSelectedSlotId] = useState<string | null>('slot_1');
  const [activeTab, setActiveTab] = useState<InspectorTab>('slots');

  const [previewSvg, setPreviewSvg] = useState('');
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<string | null>(null);

  const [captureOpen, setCaptureOpen] = useState(false);

  const [paletteResult, setPaletteResult] = useState<PaletteResult | null>(null);
  const [paletteLoading, setPaletteLoading] = useState(false);
  const [paletteError, setPaletteError] = useState<string | null>(null);

  const [exportFormat, setExportFormat] = useState<OutputFormat>('png');
  const [exportQuality, setExportQuality] = useState(90);
  const [exporting, setExporting] = useState(false);
  const [exportStatus, setExportStatus] = useState<string | null>(null);

  const [presets, setPresets] = useState<Preset[]>([]);

  const previewAbortRef = useRef<AbortController | null>(null);

  const selectedTemplate = useMemo(() => {
    return templates.find((t) => t.id === scene.templateId) || templates[0] || null;
  }, [templates, scene.templateId]);

  useEffect(() => {
    const controller = new AbortController();
    setTemplatesLoading(true);
    listTemplates(undefined, controller.signal)
      .then((res) => {
        setTemplates(res.templates);
        setTemplatesError(null);
        if (res.templates.length > 0) {
          setScene((prev) => {
            const exists = res.templates.some((t) => t.id === prev.templateId);
            const first = res.templates[0];
            if (!exists) {
              setSelectedSlotId(first.slots[0]?.id ?? null);
              return { ...prev, templateId: first.id };
            }
            const cur = res.templates.find((t) => t.id === prev.templateId);
            if (cur) {
              setSelectedSlotId((s) =>
                s && cur.slots.some((sl) => sl.id === s) ? s : cur.slots[0]?.id ?? null,
              );
            }
            return prev;
          });
        }
      })
      .catch((err) => {
        if ((err as Error).name !== 'AbortError') {
          setTemplatesError(err instanceof Error ? err.message : 'Failed to load templates.');
        }
      })
      .finally(() => {
        setTemplatesLoading(false);
      });

    listPresets(controller.signal)
      .then((res) => setPresets(res.presets))
      .catch(() => {
        // Presets list failure shouldn't block studio boot.
      });

    return () => controller.abort();
  }, []);

  // Debounced live SVG preview (~40ms) with clean abort on rapid updates.
  useEffect(() => {
    if (!scene.templateId) return;

    const timer = window.setTimeout(() => {
      previewAbortRef.current?.abort();
      const controller = new AbortController();
      previewAbortRef.current = controller;

      setPreviewLoading(true);
      previewScene(scene, controller.signal)
        .then((svg) => {
          setPreviewSvg(svg);
          setPreviewError(null);
        })
        .catch((err) => {
          if ((err as Error).name !== 'AbortError') {
            setPreviewError(err instanceof Error ? err.message : 'Preview render failed.');
          }
        })
        .finally(() => {
          if (previewAbortRef.current === controller) {
            setPreviewLoading(false);
          }
        });
    }, 40);

    return () => {
      window.clearTimeout(timer);
    };
  }, [scene]);

  useEffect(() => {
    return () => previewAbortRef.current?.abort();
  }, []);

  const assignUploadedAsset = useCallback((asset: AssetInfo, targetSlotId?: string) => {
    setScene((prev) => {
      if (targetSlotId) {
        return {
          ...prev,
          slots: {
            ...(prev.slots || {}),
            [targetSlotId]: {
              ...(prev.slots?.[targetSlotId] || {}),
              source: asset.assetUri,
            },
          },
        };
      }
      return {
        ...prev,
        images: [...(prev.images || []), asset.assetUri],
      };
    });
  }, []);

  const handleUploadImageFiles = useCallback(
    async (files: File[], targetSlotId?: string) => {
      for (let i = 0; i < files.length; i++) {
        const file = files[i];
        try {
          const uploaded = await uploadAssetFile(file, file.name || 'image.png');
          assignUploadedAsset(uploaded, i === 0 ? targetSlotId : undefined);
        } catch (err) {
          setPreviewError(err instanceof Error ? err.message : 'Image upload failed.');
        }
      }
    },
    [assignUploadedAsset],
  );

  // Global clipboard paste listener (Ctrl+V / Cmd+V) for screenshot paste.
  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      const imageFiles: File[] = [];
      const items = e.clipboardData?.items;
      if (items) {
        for (const item of Array.from(items)) {
          if (item.type.startsWith('image/')) {
            const file = item.getAsFile();
            if (file) imageFiles.push(file);
          }
        }
      }
      if (imageFiles.length === 0 && e.clipboardData?.files) {
        for (const file of Array.from(e.clipboardData.files)) {
          if (file.type.startsWith('image/')) imageFiles.push(file);
        }
      }
      if (imageFiles.length === 0) return;
      e.preventDefault();
      void handleUploadImageFiles(imageFiles, selectedSlotId ?? undefined);
    };

    window.addEventListener('paste', onPaste);
    return () => window.removeEventListener('paste', onPaste);
  }, [handleUploadImageFiles, selectedSlotId]);

  const handleSelectTemplate = (tmpl: TemplateSummary) => {
    const firstSlot = tmpl.slots.find((s) => s.hero === 1)?.id ?? tmpl.slots[0]?.id ?? null;
    setSelectedSlotId(firstSlot);
    setScene((prev) => ({
      ...prev,
      templateId: tmpl.id,
      slots: {},
    }));
  };

  const handleSlotOffsetChange = useCallback((slotId: string, offsetX: number, offsetY: number) => {
    setScene((prev) => ({
      ...prev,
      slots: {
        ...(prev.slots || {}),
        [slotId]: {
          ...(prev.slots?.[slotId] || {}),
          offsetX,
          offsetY,
        },
      },
    }));
  }, []);

  const handleUploadBgImage = async (file: File) => {
    const asset = await uploadAssetFile(file, file.name || 'background.png');
    setScene((prev) => ({
      ...prev,
      background: {
        ...(prev.background || {}),
        type: 'image',
        image: asset.assetUri,
      },
    }));
  };

  const handleUploadLogoImage = async (file: File) => {
    const asset = await uploadAssetFile(file, file.name || 'logo.png');
    setScene((prev) => ({
      ...prev,
      overlay: {
        ...(prev.overlay || {}),
        logo: asset.assetUri,
      },
    }));
  };

  const handleMatchPalette = async (source: string): Promise<PaletteResult | null> => {
    setPaletteLoading(true);
    setPaletteError(null);
    try {
      const res = await extractPalette(source);
      setPaletteResult(res);
      const gradient =
        res.suggestedGradients[0] && res.suggestedGradients[0].length >= 2
          ? res.suggestedGradients[0]
          : [res.dominant, res.palette[1] || res.dominant];
      setScene((prev) => ({
        ...prev,
        background: {
          ...(prev.background || {}),
          type: 'linear',
          colors: gradient,
          angle: 135,
        },
        overlay: {
          ...(prev.overlay || {}),
          titleColor: res.foreground,
          subtitleColor: res.foreground,
        },
      }));
      return res;
    } catch (err) {
      setPaletteError(err instanceof Error ? err.message : 'Palette extraction failed.');
      return null;
    } finally {
      setPaletteLoading(false);
    }
  };

  const handleExport = async () => {
    setExporting(true);
    setExportStatus(null);
    try {
      const result = await renderSceneRaw({
        scene,
        format: exportFormat,
        quality: exportQuality,
        save: true,
        raw: true,
      });

      if (typeof URL !== 'undefined' && typeof URL.createObjectURL === 'function') {
        const blobUrl = URL.createObjectURL(result.blob);
        const link = document.createElement('a');
        link.href = blobUrl;
        link.download = result.filename;
        document.body.appendChild(link);
        link.click();
        link.remove();
        if (typeof URL.revokeObjectURL === 'function') {
          URL.revokeObjectURL(blobUrl);
        }
      }

      const kb = Math.max(1, Math.round(result.blob.size / 1024));
      setExportStatus(`Exported ${result.filename} (${kb} KB)`);
    } catch (err) {
      setExportStatus(err instanceof Error ? err.message : 'Export failed.');
    } finally {
      setExporting(false);
    }
  };

  const handleSavePreset = async (name: string) => {
    const saved = await savePreset({ name, scene });
    setPresets((prev) => [saved, ...prev.filter((p) => p.id !== saved.id)]);
  };

  const handleLoadPreset = (preset: Preset) => {
    setScene(preset.scene);
    const tmpl = templates.find((t) => t.id === preset.scene.templateId);
    setSelectedSlotId(tmpl?.slots[0]?.id ?? null);
  };

  const handleDeletePreset = async (id: string) => {
    await deletePreset(id);
    setPresets((prev) => prev.filter((p) => p.id !== id));
  };

  return (
    <div className="h-screen w-screen flex flex-col overflow-hidden bg-[var(--ink-2)] text-[var(--ink-12)]">
      <header className="h-[52px] shrink-0 px-4 border-b border-[var(--ink-6)] bg-[var(--surface-top)] flex items-center justify-between gap-4">
        <div className="flex items-center gap-3 min-w-0">
          <div className="w-7 h-7 rounded-[7px] bg-[var(--ink-12)] text-[var(--ink-1)] flex items-center justify-center shadow-xs shrink-0">
            <Layers className="w-4 h-4" strokeWidth={1.75} />
          </div>
          <div className="flex items-center gap-2 min-w-0">
            <span className="text-[14px] font-medium tracking-[-0.01em] text-[var(--ink-12)]">
              CoverCraft
            </span>
            {selectedTemplate && (
              <span className="px-2 py-0.5 rounded-full bg-[var(--ink-3)] text-[11.5px] text-[var(--ink-11)] truncate">
                {selectedTemplate.name} · {selectedTemplate.slotCount}{' '}
                {selectedTemplate.slotCount === 1 ? 'slot' : 'slots'}
              </span>
            )}
          </div>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setCaptureOpen(true)}
            className="tactile-btn h-8 px-3 rounded-[6px] text-[12.5px] font-medium inline-flex items-center gap-1.5 cursor-pointer"
          >
            <Globe className="w-3.5 h-3.5" />
            Capture URL
          </button>
          <button
            type="button"
            onClick={() => {
              setActiveTab('export');
              void handleExport();
            }}
            className="tactile-primary h-8 px-3.5 rounded-[6px] text-[12.5px] font-medium inline-flex items-center gap-1.5 cursor-pointer"
          >
            <Download className="w-3.5 h-3.5" />
            Export
          </button>
        </div>
      </header>

      <div className="flex-1 min-h-0 flex">
        <SidebarTemplates
          templates={templates}
          selectedTemplateId={scene.templateId}
          onSelectTemplate={handleSelectTemplate}
          loading={templatesLoading}
          error={templatesError}
        />

        <CanvasStage
          template={selectedTemplate}
          scene={scene}
          previewSvg={previewSvg}
          previewLoading={previewLoading}
          previewError={previewError}
          selectedSlotId={selectedSlotId}
          onSelectSlot={setSelectedSlotId}
          onSlotOffsetChange={handleSlotOffsetChange}
          onUploadImageFiles={handleUploadImageFiles}
        />

        <InspectorPanel
          activeTab={activeTab}
          onTabChange={setActiveTab}
          template={selectedTemplate}
          scene={scene}
          selectedSlotId={selectedSlotId}
          onSelectSlot={setSelectedSlotId}
          onUpdateScene={setScene}
          onUploadFiles={handleUploadImageFiles}
          onUploadBgImage={handleUploadBgImage}
          onUploadLogoImage={handleUploadLogoImage}
          onOpenCapture={() => setCaptureOpen(true)}
          onMatchPalette={handleMatchPalette}
          paletteResult={paletteResult}
          paletteLoading={paletteLoading}
          paletteError={paletteError}
          exportFormat={exportFormat}
          exportQuality={exportQuality}
          exporting={exporting}
          exportStatus={exportStatus}
          onExportFormatChange={setExportFormat}
          onExportQualityChange={setExportQuality}
          onExport={handleExport}
          presets={presets}
          onSavePreset={handleSavePreset}
          onLoadPreset={handleLoadPreset}
          onDeletePreset={handleDeletePreset}
        />
      </div>

      <CaptureUrlModal
        open={captureOpen}
        selectedSlotId={selectedSlotId}
        onClose={() => setCaptureOpen(false)}
        onCaptured={assignUploadedAsset}
      />
    </div>
  );
}
