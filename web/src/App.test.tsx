import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import type { TemplateSummary } from './types/scene';

const MOCK_TEMPLATES: TemplateSummary[] = [
  {
    id: 'desktop_001',
    name: 'Desktop 001',
    category: 'desktop',
    slotCount: 1,
    tags: ['single', 'hero'],
    width: 1600,
    height: 1200,
    slots: [
      {
        id: 'slot_1',
        x: 71,
        y: 191,
        width: 1456,
        height: 818,
        rotation: 0,
        radius: 73,
        opacity: 1,
        zIndex: 1,
        hero: 1,
        shadow: { preset: 'none' },
      },
    ],
  },
  {
    id: 'desktop_008',
    name: 'Desktop 008',
    category: 'desktop',
    slotCount: 2,
    tags: ['duo', 'layered'],
    width: 1600,
    height: 1200,
    slots: [
      {
        id: 'slot_1',
        x: 180,
        y: 130,
        width: 1000,
        height: 600,
        rotation: 0,
        radius: 40,
        opacity: 1,
        zIndex: 2,
        hero: 1,
        shadow: { preset: 'md' },
      },
      {
        id: 'slot_2',
        x: 420,
        y: 420,
        width: 900,
        height: 540,
        rotation: 0,
        radius: 40,
        opacity: 1,
        zIndex: 1,
        hero: 0,
        shadow: { preset: 'sm' },
      },
    ],
  },
  {
    id: 'mobile_001',
    name: 'Mobile Showcase 001',
    category: 'mobile',
    slotCount: 3,
    tags: ['phone', 'trio'],
    width: 1600,
    height: 1200,
    slots: [
      {
        id: 'slot_1',
        x: 200,
        y: 150,
        width: 340,
        height: 740,
        rotation: -6,
        radius: 36,
        opacity: 1,
        zIndex: 1,
        hero: 1,
        shadow: { preset: 'md' },
      },
      {
        id: 'slot_2',
        x: 630,
        y: 120,
        width: 340,
        height: 740,
        rotation: 0,
        radius: 36,
        opacity: 1,
        zIndex: 2,
        hero: 2,
        shadow: { preset: 'lg' },
      },
      {
        id: 'slot_3',
        x: 1060,
        y: 150,
        width: 340,
        height: 740,
        rotation: 6,
        radius: 36,
        opacity: 1,
        zIndex: 1,
        hero: 0,
        shadow: { preset: 'md' },
      },
    ],
  },
];

describe('CoverCraft Studio App', () => {
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString();

      if (url.startsWith('/api/templates')) {
        return new Response(
          JSON.stringify({ templates: MOCK_TEMPLATES, total: MOCK_TEMPLATES.length }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      if (url === '/api/presets' && (!init?.method || init.method === 'GET')) {
        return new Response(JSON.stringify({ presets: [], total: 0 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }

      if (url === '/api/presets' && init?.method === 'POST') {
        const body = init.body ? JSON.parse(String(init.body)) : {};
        return new Response(
          JSON.stringify({
            id: 'preset-test01',
            name: body.name,
            createdAt: '2026-12-02T12:00:00Z',
            updatedAt: '2026-12-02T12:00:00Z',
            scene: body.scene,
          }),
          { status: 201, headers: { 'Content-Type': 'application/json' } },
        );
      }

      if (url === '/api/presets/preset-test01' && init?.method === 'DELETE') {
        return new Response(JSON.stringify({ deleted: true, id: 'preset-test01' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }

      if (url === '/api/assets' && init?.method === 'POST') {
        return new Response(
          JSON.stringify({
            id: 'abc123-def456',
            assetUri: 'asset://abc123-def456',
            url: '/api/assets/abc123-def456',
            mimeType: 'image/png',
            width: 800,
            height: 600,
          }),
          { status: 201, headers: { 'Content-Type': 'application/json' } },
        );
      }

      if (url === '/api/preview') {
        const body = init?.body ? JSON.parse(String(init.body)) : {};
        return new Response(
          `<svg xmlns="http://www.w3.org/2000/svg" width="1600" height="1200"><text>${body.templateId}</text></svg>`,
          { status: 200, headers: { 'Content-Type': 'image/svg+xml' } },
        );
      }

      if (url.startsWith('/api/render')) {
        return new Response(new Blob(['png-bytes'], { type: 'image/png' }), {
          status: 200,
          headers: {
            'Content-Type': 'image/png',
            'Content-Disposition': 'inline; filename="cover.png"',
          },
        });
      }

      if (url === '/api/palette') {
        return new Response(
          JSON.stringify({
            dominant: '#4F46E5',
            palette: ['#4F46E5', '#EC4899', '#0F172A'],
            foreground: '#FFFFFF',
            suggestedGradients: [
              ['#4F46E5', '#EC4899'],
              ['#4F46E5', '#1E1B4B'],
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }

      if (url === '/api/capture') {
        return new Response(
          JSON.stringify({
            error: 'browser unavailable: CHROME_WS_URL is not set (start browserless profile)',
          }),
          { status: 503, headers: { 'Content-Type': 'application/json' } },
        );
      }

      return new Response(JSON.stringify({ error: 'not found' }), { status: 404 });
    });

    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('renders category filter tabs, slot filters, and filters templates dynamically', async () => {
    render(<App />);

    expect(await screen.findByRole('tab', { name: /All \(3\)/i })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: /Desktop \(2\)/i })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: /Mobile \(1\)/i })).toBeInTheDocument();

    expect(screen.getByText('Desktop 001')).toBeInTheDocument();
    expect(screen.getByText('Mobile Showcase 001')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: /Mobile \(1\)/i }));
    expect(screen.queryByText('Desktop 001')).not.toBeInTheDocument();
    expect(screen.getByText('Mobile Showcase 001')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('tab', { name: /All \(3\)/i }));
    fireEvent.change(screen.getByPlaceholderText(/Search templates/i), {
      target: { value: 'layered' },
    });
    expect(screen.queryByText('Desktop 001')).not.toBeInTheDocument();
    expect(screen.getByText('Desktop 008')).toBeInTheDocument();
  });

  it('selects a template, requests preview, and allows selecting a slot hitbox', async () => {
    render(<App />);

    const card = await screen.findByRole('button', { name: /Desktop 008/i });
    fireEvent.click(card);

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.templateId).toBe('desktop_008');
    });

    const slot2Hitbox = await screen.findByRole('button', { name: /Select slot slot_2/i });
    fireEvent.click(slot2Hitbox);

    fireEvent.click(screen.getByRole('tab', { name: /^Frame$/i }));
    expect(screen.getByDisplayValue('slot_2')).toBeInTheDocument();
  });

  it('shows canvas preset selector and triggers export render with selected preset and format', async () => {
    const createObjUrl = vi.fn(() => 'blob:mock-url');
    const revokeObjUrl = vi.fn();
    vi.stubGlobal('URL', {
      ...URL,
      createObjectURL: createObjUrl,
      revokeObjectURL: revokeObjUrl,
    });
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

    render(<App />);
    await screen.findByText('Desktop 001');

    fireEvent.click(screen.getByRole('tab', { name: /^Export$/i }));

    const presetSelect = screen.getByLabelText(/Canvas preset/i);
    expect(presetSelect).toBeInTheDocument();
    fireEvent.change(presetSelect, { target: { value: 'og' } });

    fireEvent.click(screen.getByRole('button', { name: /^webp$/i }));
    fireEvent.click(screen.getByRole('button', { name: /Export & Download/i }));

    await waitFor(() => {
      const renderCall = fetchMock.mock.calls.find(([u]) => String(u).startsWith('/api/render'));
      expect(renderCall).toBeTruthy();
      const body = JSON.parse(String(renderCall?.[1]?.body ?? '{}'));
      expect(body.format).toBe('webp');
      expect(body.scene.preset).toBe('og');
    });
  });

  it('surfaces clear error message when Capture URL sidecar returns 503', async () => {
    render(<App />);
    await screen.findByText('Desktop 001');

    fireEvent.click(screen.getByRole('button', { name: /Capture URL/i }));
    const urlInput = screen.getByPlaceholderText(/https:\/\/example\.com/i);
    fireEvent.change(urlInput, { target: { value: 'https://example.com' } });
    fireEvent.click(screen.getByRole('button', { name: /Capture Screenshot/i }));

    expect(await screen.findByText(/browser unavailable/i)).toBeInTheDocument();
  });

  it('extracts palette from an assigned slot image and applies gradient + contrast foreground', async () => {
    render(<App />);
    await screen.findByText('Desktop 001');

    const urlInput = screen.getByPlaceholderText(/Paste image URL or data:/i);
    fireEvent.change(urlInput, { target: { value: 'https://cdn.example.com/screen.png' } });
    fireEvent.click(screen.getByRole('button', { name: /Add Image/i }));

    const matchBtn = await screen.findByRole('button', { name: /Match Palette/i });
    fireEvent.click(matchBtn);

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.background.type).toBe('linear');
      expect(lastBody.background.colors).toEqual(['#4F46E5', '#EC4899']);
      expect(lastBody.overlay.titleColor).toBe('#FFFFFF');
    });
  });

  it('saves and deletes presets and supports clipboard image paste upload', async () => {
    render(<App />);
    await screen.findByText('Desktop 001');

    // Clipboard paste image uploads via POST /api/assets and assigns to selected slot_1.
    const pngFile = new File([new Uint8Array([137, 80, 78, 71])], 'clip.png', {
      type: 'image/png',
    });
    const pasteEvent = new Event('paste', { bubbles: true }) as ClipboardEvent;
    Object.defineProperty(pasteEvent, 'clipboardData', {
      value: {
        items: [
          {
            type: 'image/png',
            getAsFile: () => pngFile,
          },
        ],
        files: [pngFile],
      },
    });
    window.dispatchEvent(pasteEvent);

    await waitFor(() => {
      const assetCall = fetchMock.mock.calls.find(([u]) => u === '/api/assets');
      expect(assetCall).toBeTruthy();
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.slots?.slot_1?.source).toBe('asset://abc123-def456');
    });

    // Save and delete a preset in the Export tab.
    fireEvent.click(screen.getByRole('tab', { name: /^Export$/i }));
    fireEvent.change(screen.getByPlaceholderText(/Preset name/i), {
      target: { value: 'Dribbble Hero' },
    });
    fireEvent.click(screen.getByRole('button', { name: /^Save$/i }));

    expect(await screen.findByText('Dribbble Hero')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Delete preset Dribbble Hero/i }));
    await waitFor(() => {
      expect(screen.queryByText('Dribbble Hero')).not.toBeInTheDocument();
    });
  });
});
