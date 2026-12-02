import { useMemo, useState } from 'react';
import { Search } from 'lucide-react';
import type { SlotSpec, TemplateSummary } from '../types/scene';

export interface SidebarTemplatesProps {
  templates: TemplateSummary[];
  selectedTemplateId: string;
  onSelectTemplate: (template: TemplateSummary) => void;
  loading?: boolean;
  error?: string | null;
}

type CategoryFilter = 'all' | 'desktop' | 'mobile';
type SlotCountFilter = 'any' | '1' | '2' | '3' | '4+';

function TemplateThumbnail({
  template,
  selected,
}: {
  template: TemplateSummary;
  selected: boolean;
}) {
  const orderedSlots = useMemo(() => {
    return [...(template.slots || [])].sort((a, b) => a.zIndex - b.zIndex);
  }, [template.slots]);

  return (
    <svg
      viewBox={`0 0 ${template.width} ${template.height}`}
      className="w-full h-full block rounded-[5px]"
      aria-hidden="true"
    >
      <rect
        x={0}
        y={0}
        width={template.width}
        height={template.height}
        fill={selected ? '#eef2ff' : '#f1f0ef'}
      />
      {orderedSlots.map((slot: SlotSpec, index: number) => {
        const cx = slot.x + slot.width * 0.5;
        const cy = slot.y + slot.height * 0.5;
        const transform = `translate(${cx}, ${cy}) rotate(${slot.rotation || 0}) translate(${-slot.width * 0.5}, ${-slot.height * 0.5})`;
        const isHero = slot.hero === 1 || (slot.hero === 0 && index === orderedSlots.length - 1);
        const fill = selected
          ? isHero
            ? '#ffffff'
            : '#e0e7ff'
          : isHero
            ? '#ffffff'
            : '#e2e1de';
        const stroke = selected ? '#6366f1' : '#bcbbb5';

        return (
          <g key={slot.id} transform={transform} opacity={slot.opacity > 0 ? slot.opacity : 1}>
            <rect
              x={0}
              y={0}
              width={slot.width}
              height={slot.height}
              rx={Math.max(0, slot.radius)}
              ry={Math.max(0, slot.radius)}
              fill={fill}
              stroke={stroke}
              strokeWidth={18}
            />
          </g>
        );
      })}
    </svg>
  );
}

export function SidebarTemplates({
  templates,
  selectedTemplateId,
  onSelectTemplate,
  loading = false,
  error = null,
}: SidebarTemplatesProps) {
  const [category, setCategory] = useState<CategoryFilter>('all');
  const [slotFilter, setSlotFilter] = useState<SlotCountFilter>('any');
  const [query, setQuery] = useState('');

  const counts = useMemo(() => {
    let desktop = 0;
    let mobile = 0;
    for (const t of templates) {
      const cat = (t.category || '').toLowerCase();
      if (cat === 'desktop') desktop++;
      else if (cat === 'mobile') mobile++;
    }
    return { all: templates.length, desktop, mobile };
  }, [templates]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return templates.filter((t) => {
      const cat = (t.category || '').toLowerCase();
      if (category !== 'all' && cat !== category) return false;

      if (slotFilter === '1' && t.slotCount !== 1) return false;
      if (slotFilter === '2' && t.slotCount !== 2) return false;
      if (slotFilter === '3' && t.slotCount !== 3) return false;
      if (slotFilter === '4+' && t.slotCount < 4) return false;

      if (q) {
        const matchesText =
          (t.id || '').toLowerCase().includes(q) ||
          (t.name || '').toLowerCase().includes(q) ||
          cat.includes(q) ||
          (t.tags || []).some((tag) => tag.toLowerCase().includes(q));
        if (!matchesText) return false;
      }
      return true;
    });
  }, [templates, category, slotFilter, query]);

  return (
    <aside
      aria-label="Templates"
      className="w-[292px] shrink-0 h-full flex flex-col border-r border-[var(--ink-6)] bg-[var(--ink-2)] select-none"
    >
      <div className="p-3 space-y-2.5 border-b border-[var(--ink-6)] bg-[var(--ink-1)]">
        <div className="relative">
          <Search
            className="w-3.5 h-3.5 text-[var(--ink-9)] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
            strokeWidth={1.75}
          />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search templates, tags…"
            aria-label="Search templates"
            className="tactile-well w-full h-8 pl-8 pr-2.5 rounded-[6px] text-[12px] placeholder:text-[var(--ink-9)]"
          />
        </div>

        <div
          role="tablist"
          aria-label="Template category"
          className="grid grid-cols-3 gap-1 p-0.5 rounded-[7px] bg-[var(--ink-3)]"
        >
          {(
            [
              { id: 'all', label: `All (${counts.all})` },
              { id: 'desktop', label: `Desktop (${counts.desktop})` },
              { id: 'mobile', label: `Mobile (${counts.mobile})` },
            ] as const
          ).map((tab) => {
            const active = category === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => setCategory(tab.id)}
                className={`h-7 px-1.5 rounded-[5px] text-[11.5px] font-medium transition-colors cursor-pointer whitespace-nowrap ${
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

        <div className="flex items-center justify-between gap-1">
          <span className="text-[11px] font-medium text-[var(--ink-10)]">Slots</span>
          <div className="flex items-center gap-1" role="group" aria-label="Filter by slot count">
            {(['any', '1', '2', '3', '4+'] as const).map((val) => {
              const active = slotFilter === val;
              return (
                <button
                  key={val}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setSlotFilter(val)}
                  className={`h-6 px-2 rounded-full text-[11px] font-medium cursor-pointer transition-colors ${
                    active
                      ? 'bg-[var(--ink-12)] text-[var(--ink-1)]'
                      : 'bg-[var(--surface-top)] text-[var(--ink-11)] shadow-[0_0_0_1px_rgb(33_32_28/0.08)] hover:text-[var(--ink-12)]'
                  }`}
                >
                  {val === 'any' ? 'Any' : val}
                </button>
              );
            })}
          </div>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-3">
        {loading ? (
          <div className="py-10 text-center text-[12px] text-[var(--ink-10)]">
            Loading templates…
          </div>
        ) : error ? (
          <div className="p-3 rounded-[8px] bg-red-50 text-red-700 text-[12px] border border-red-200">
            {error}
          </div>
        ) : filtered.length === 0 ? (
          <div className="py-10 text-center text-[12px] text-[var(--ink-10)]">
            No templates match the current filters.
          </div>
        ) : (
          <div className="grid grid-cols-2 gap-2.5">
            {filtered.map((t) => {
              const selected = t.id === selectedTemplateId;
              return (
                <button
                  key={t.id}
                  type="button"
                  data-template-card="true"
                  onClick={() => onSelectTemplate(t)}
                  aria-pressed={selected}
                  className={`group text-left rounded-[8px] p-1.5 transition-all cursor-pointer bg-[var(--surface-top)] ${
                    selected
                      ? 'ring-2 ring-indigo-500 shadow-[0_2px_6px_-1px_rgb(99_102_241/0.22)]'
                      : 'shadow-[0_0_0_1px_rgb(33_32_28/0.08),0_1px_2px_0_rgb(33_32_28/0.08)] hover:shadow-[0_0_0_1px_rgb(33_32_28/0.16),0_2px_4px_0_rgb(33_32_28/0.1)]'
                  }`}
                >
                  <div className="aspect-[4/3] w-full overflow-hidden rounded-[5px]">
                    <TemplateThumbnail template={t} selected={selected} />
                  </div>
                  <div className="mt-1.5 px-0.5 flex items-center justify-between gap-1">
                    <span className="text-[11.5px] font-medium text-[var(--ink-12)] truncate">
                      {t.name}
                    </span>
                    <span className="text-[10.5px] text-[var(--ink-10)] tabular-nums shrink-0">
                      {t.slotCount}
                    </span>
                  </div>
                </button>
              );
            })}
          </div>
        )}
      </div>
    </aside>
  );
}
