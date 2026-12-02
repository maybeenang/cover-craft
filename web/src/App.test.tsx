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
  type FetchFn = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
  let defaultFetch: FetchFn;
  let fetchMock: ReturnType<typeof vi.fn<FetchFn>>;

  beforeEach(() => {
    defaultFetch = async (input: RequestInfo | URL, init?: RequestInit) => {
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
    };

    fetchMock = vi.fn(defaultFetch);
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

  it('filters templates by slot count (1, 2, 3, 4+) and handles null tags safely', async () => {
    const templatesWithFour: TemplateSummary[] = [
      ...MOCK_TEMPLATES,
      {
        id: 'desktop_020',
        name: 'Desktop Quad 020',
        category: 'desktop',
        slotCount: 4,
        tags: null as unknown as string[],
        width: 1600,
        height: 1200,
        slots: [
          {
            id: 'slot_1',
            x: 100,
            y: 100,
            width: 600,
            height: 400,
            rotation: 0,
            radius: 20,
            opacity: 1,
            zIndex: 1,
            hero: 1,
            shadow: { preset: 'sm' },
          },
          {
            id: 'slot_2',
            x: 800,
            y: 100,
            width: 600,
            height: 400,
            rotation: 0,
            radius: 20,
            opacity: 1,
            zIndex: 1,
            hero: 0,
            shadow: { preset: 'sm' },
          },
          {
            id: 'slot_3',
            x: 100,
            y: 600,
            width: 600,
            height: 400,
            rotation: 0,
            radius: 20,
            opacity: 1,
            zIndex: 1,
            hero: 0,
            shadow: { preset: 'sm' },
          },
          {
            id: 'slot_4',
            x: 800,
            y: 600,
            width: 600,
            height: 400,
            rotation: 0,
            radius: 20,
            opacity: 1,
            zIndex: 1,
            hero: 0,
            shadow: { preset: 'sm' },
          },
        ],
      },
    ];

    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.startsWith('/api/templates')) {
        return new Response(
          JSON.stringify({ templates: templatesWithFour, total: templatesWithFour.length }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return defaultFetch(input, init);
    });

    render(<App />);
    expect(await screen.findByText('Desktop Quad 020')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^1$/ }));
    expect(screen.getByText('Desktop 001')).toBeInTheDocument();
    expect(screen.queryByText('Desktop 008')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^2$/ }));
    expect(screen.getByText('Desktop 008')).toBeInTheDocument();
    expect(screen.queryByText('Desktop 001')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^3$/ }));
    expect(screen.getByText('Mobile Showcase 001')).toBeInTheDocument();
    expect(screen.queryByText('Desktop Quad 020')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^4\+$/ }));
    expect(screen.getByText('Desktop Quad 020')).toBeInTheDocument();
    expect(screen.queryByText('Mobile Showcase 001')).not.toBeInTheDocument();

    // Search with null tags must not throw.
    fireEvent.click(screen.getByRole('button', { name: /^Any$/ }));
    fireEvent.change(screen.getByPlaceholderText(/Search templates/i), {
      target: { value: 'quad' },
    });
    expect(screen.getByText('Desktop Quad 020')).toBeInTheDocument();
    expect(screen.queryByText('Desktop 001')).not.toBeInTheDocument();
  });

  it('computes exact fitted stage dimensions on ResizeObserver and drags slot offset accurately with pointercancel cleanup', async () => {
    class MockResizeObserver {
      private cb: ResizeObserverCallback;
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb;
      }
      observe(target: Element) {
        this.cb(
          [
            {
              target,
              contentRect: { width: 800, height: 448 } as DOMRectReadOnly,
            } as ResizeObserverEntry,
          ],
          this as unknown as ResizeObserver,
        );
      }
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', MockResizeObserver);

    render(<App />);
    await screen.findByText('Desktop 001');

    // Switch to Square (1080x1080); in an 800x448 viewport minus 48px padding (752x400),
    // exact fit dimensions must be 400x400 with zero horizontal letterboxing gap.
    fireEvent.click(screen.getByRole('tab', { name: /^Export$/i }));
    fireEvent.change(screen.getByLabelText(/Canvas preset/i), { target: { value: 'square' } });

    const stageFrame = screen.getByTestId('canvas-stage-frame');
    await waitFor(() => {
      expect(stageFrame).toHaveStyle({ width: '400px', height: '400px' });
    });

    // Switch back to Dribbble (1600x1200) and drag slot_1 hitbox.
    fireEvent.change(screen.getByLabelText(/Canvas preset/i), { target: { value: 'dribbble' } });
    vi.spyOn(stageFrame, 'getBoundingClientRect').mockReturnValue({
      width: 800,
      height: 600,
      top: 0,
      left: 0,
      right: 800,
      bottom: 600,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);

    const slot1Hitbox = await screen.findByRole('button', { name: /Select slot slot_1/i });
    fireEvent.pointerDown(slot1Hitbox, { button: 0, clientX: 100, clientY: 100 });
    fireEvent(window, new MouseEvent('pointermove', { clientX: 125, clientY: 115 }));
    fireEvent(window, new MouseEvent('pointercancel'));
    // Must ignore moves after pointercancel.
    fireEvent(window, new MouseEvent('pointermove', { clientX: 250, clientY: 250 }));

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.slots?.slot_1?.offsetX).toBe(50);
      expect(lastBody.slots?.slot_1?.offsetY).toBe(30);
    });
  });

  it('surfaces background/logo upload and preset CRUD errors visibly without unhandled rejections', async () => {
    let assetErrorMsg = 'disk full';
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url === '/api/assets' && init?.method === 'POST') {
        return new Response(JSON.stringify({ error: assetErrorMsg }), {
          status: 500,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url === '/api/presets' && (!init?.method || init.method === 'GET')) {
        return new Response(
          JSON.stringify({
            presets: [
              {
                id: 'preset-keep',
                name: 'Existing Preset',
                createdAt: '2026-12-02T12:00:00Z',
                updatedAt: '2026-12-02T12:00:00Z',
                scene: { templateId: 'desktop_001', preset: 'dribbble' },
              },
            ],
            total: 1,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      if (url === '/api/presets' && init?.method === 'POST') {
        return new Response(JSON.stringify({ error: 'preset write failed' }), {
          status: 500,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      if (url === '/api/presets/preset-keep' && init?.method === 'DELETE') {
        return new Response(JSON.stringify({ error: 'delete denied' }), {
          status: 500,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return defaultFetch(input, init);
    });

    render(<App />);
    await screen.findByText('Desktop 001');

    // Background image upload error
    fireEvent.click(screen.getByRole('tab', { name: /^Backdrop$/i }));
    fireEvent.click(screen.getByRole('button', { name: /^image$/i }));
    const bgInput = screen.getByLabelText(/Upload background image/i);
    fireEvent.change(bgInput, {
      target: { files: [new File(['bad'], 'bg.png', { type: 'image/png' })] },
    });
    expect(await screen.findByText(/disk full/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Dismiss upload error/i }));
    expect(screen.queryByText(/disk full/i)).not.toBeInTheDocument();

    // Logo image upload error
    assetErrorMsg = 'logo too large';
    fireEvent.click(screen.getByRole('tab', { name: /^Text$/i }));
    const logoInput = screen.getByLabelText(/Upload logo image/i);
    fireEvent.change(logoInput, {
      target: { files: [new File(['bad'], 'logo.png', { type: 'image/png' })] },
    });
    expect(await screen.findByText(/logo too large/i)).toBeInTheDocument();

    // Preset save error preserves input name and surfaces alert
    fireEvent.click(screen.getByRole('tab', { name: /^Export$/i }));
    const presetInput = screen.getByPlaceholderText(/Preset name/i);
    fireEvent.change(presetInput, { target: { value: 'Failed Preset' } });
    fireEvent.click(screen.getByRole('button', { name: /^Save$/i }));
    expect(await screen.findByText(/preset write failed/i)).toBeInTheDocument();
    expect(presetInput).toHaveValue('Failed Preset');

    // Preset delete error keeps preset in list and surfaces alert
    expect(screen.getByText('Existing Preset')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Delete preset Existing Preset/i }));
    expect(await screen.findByText(/delete denied/i)).toBeInTheDocument();
    expect(screen.getByText('Existing Preset')).toBeInTheDocument();
  });

  it('infers custom preset for saved scenes with width/height and edits custom dimensions smoothly', async () => {
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url === '/api/presets' && (!init?.method || init.method === 'GET')) {
        return new Response(
          JSON.stringify({
            presets: [
              {
                id: 'preset-custom-implicit',
                name: 'Implicit Custom 800x600',
                createdAt: '2026-12-02T12:00:00Z',
                updatedAt: '2026-12-02T12:00:00Z',
                scene: {
                  templateId: 'desktop_001',
                  width: 800,
                  height: 600,
                },
              },
            ],
            total: 1,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return defaultFetch(input, init);
    });

    render(<App />);
    await screen.findByText('Desktop 001');

    fireEvent.click(screen.getByRole('tab', { name: /^Export$/i }));

    // (a) Saved preset omitting `preset` with { width: 800, height: 600 } displays `custom` and loads custom inputs.
    const presetButton = await screen.findByRole('button', { name: /^Implicit Custom 800x600/i });
    expect(presetButton).toHaveTextContent('desktop_001 · custom');
    fireEvent.click(presetButton);

    const presetSelect = screen.getByLabelText(/Canvas preset/i) as HTMLSelectElement;
    expect(presetSelect.value).toBe('custom');

    const widthInput = screen.getByLabelText(/Width \(px\)/i) as HTMLInputElement;
    const heightInput = screen.getByLabelText(/Height \(px\)/i) as HTMLInputElement;
    expect(widthInput).toHaveValue(800);
    expect(heightInput).toHaveValue(600);

    // (b) Clearing and typing 1280 commits 1280 cleanly without snapping back to 1600.
    fireEvent.change(widthInput, { target: { value: '' } });
    expect(widthInput.value).toBe('');

    fireEvent.change(widthInput, { target: { value: '1' } });
    expect(widthInput.value).toBe('1');

    fireEvent.change(widthInput, { target: { value: '1280' } });
    expect(widthInput).toHaveValue(1280);

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.width).toBe(1280);
      expect(lastBody.height).toBe(600);
    });

    // Invalid draft (< 64) stays editable while typing, then reverts to last committed value on blur.
    fireEvent.change(widthInput, { target: { value: '32' } });
    expect(widthInput.value).toBe('32');
    fireEvent.blur(widthInput);
    expect(widthInput).toHaveValue(1280);

    // Pressing Enter normalizes and commits valid custom height.
    fireEvent.change(heightInput, { target: { value: '0720' } });
    fireEvent.keyDown(heightInput, { key: 'Enter' });
    expect(heightInput).toHaveValue(720);
  });

  it('unfocuses selected slot on outside click or Escape, adjusts image zoom/pan, resets params, and supports custom shadows', async () => {
    render(<App />);

    const slotBtn = await screen.findByRole('button', { name: /Select slot slot_1/i });
    expect(slotBtn).toHaveAttribute('aria-pressed', 'true');

    // Clicking outside slot hitbox on the canvas stage unfocuses slot_1 (removes purple ring).
    const stageFrame = screen.getByTestId('canvas-stage-frame');
    fireEvent.click(stageFrame);
    expect(slotBtn).toHaveAttribute('aria-pressed', 'false');

    // Re-focus slot_1, then adjust Image Zoom and 4-way Pan.
    fireEvent.click(slotBtn);
    expect(slotBtn).toHaveAttribute('aria-pressed', 'true');

    fireEvent.change(screen.getByLabelText(/Image zoom/i), { target: { value: '1.5' } });
    fireEvent.click(screen.getByRole('button', { name: /Pan image up/i }));
    fireEvent.click(screen.getByRole('button', { name: /Pan image right/i }));

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.slots?.slot_1?.imageScale).toBe(1.5);
      expect(lastBody.slots?.slot_1?.panY).toBe(-0.15);
      expect(lastBody.slots?.slot_1?.panX).toBe(0.15);
    });

    // Reset Image restores imageScale/panX/panY.
    fireEvent.click(screen.getByRole('button', { name: /^Reset Image$/i }));
    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.slots?.slot_1?.imageScale).toBeUndefined();
      expect(lastBody.slots?.slot_1?.panY).toBeUndefined();
    });

    // Escape also unfocuses active slot.
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(slotBtn).toHaveAttribute('aria-pressed', 'false');

    // Switch to Frame tab, pick extended shadow preset (Float) and custom shadow values.
    fireEvent.click(screen.getByRole('tab', { name: /^Frame$/i }));
    fireEvent.click(screen.getByRole('button', { name: /^Float$/i }));
    fireEvent.change(screen.getByLabelText(/Shadow blur/i), { target: { value: '96' } });
    fireEvent.change(screen.getByLabelText(/Shadow offset Y/i), { target: { value: '48' } });
    fireEvent.change(screen.getByLabelText(/Shadow opacity/i), { target: { value: '0.4' } });
    fireEvent.change(screen.getByLabelText(/Shadow color hex/i), { target: { value: '#4F46E5' } });

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.frame?.shadow).toBe('float');
      expect(lastBody.frame?.shadowBlur).toBe(96);
      expect(lastBody.frame?.shadowOffsetY).toBe(48);
      expect(lastBody.frame?.shadowOpacity).toBe(0.4);
      expect(lastBody.frame?.shadowColor).toBe('#4F46E5');
    });

    // Global Reset All restores default parameters cleanly.
    fireEvent.click(screen.getByRole('button', { name: /Reset All/i }));
    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.frame?.shadow).toBe('');
      expect(lastBody.frame?.shadowBlur).toBeUndefined();
      expect(lastBody.background?.color).toBe('#EEEEEE');
    });
  });

  it('persists slot-uploaded and pool images across template switches and prefills new template slots', async () => {
    let uploadCount = 0;
    fetchMock.mockImplementation(async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url === '/api/assets' && init?.method === 'POST') {
        uploadCount++;
        return new Response(
          JSON.stringify({
            id: `slot-shot-${uploadCount}`,
            assetUri: `asset://slot-shot-${uploadCount}`,
            url: `/api/assets/slot-shot-${uploadCount}`,
            mimeType: 'image/png',
            width: 800,
            height: 1600,
          }),
          { status: 201, headers: { 'Content-Type': 'application/json' } },
        );
      }
      return defaultFetch(input, init);
    });

    render(<App />);

    // Select 2-slot template Desktop 008.
    fireEvent.click(await screen.findByRole('button', { name: /Desktop 008/i }));

    // Upload an image directly to slot_1 and another directly to slot_2 via slot file inputs.
    const slotInputs = Array.from(document.querySelectorAll('input[type="file"]')).filter((el) => {
      const label = el.closest('label');
      return label && (label.textContent?.includes('Upload') || label.textContent?.includes('Replace'));
    }) as HTMLInputElement[];
    expect(slotInputs.length).toBeGreaterThanOrEqual(2);

    fireEvent.change(slotInputs[0], {
      target: { files: [new File(['a'], 'first.png', { type: 'image/png' })] },
    });
    fireEvent.change(slotInputs[1], {
      target: { files: [new File(['b'], 'second.png', { type: 'image/png' })] },
    });

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      // Desktop 008 sorts resolvedSlots by zIndex ascending (slot_2 at idx 0, hero slot_1 at idx 1).
      expect(lastBody.slots?.slot_2?.source).toBe('asset://slot-shot-1');
      expect(lastBody.slots?.slot_1?.source).toBe('asset://slot-shot-2');
      expect(lastBody.images).toEqual(['asset://slot-shot-1', 'asset://slot-shot-2']);
    });

    // Switch to Mobile Showcase 001 (3 slots) — uploaded images must persist & prefill the new template (hero first).
    fireEvent.click(screen.getByRole('button', { name: /Mobile Showcase 001/i }));

    await waitFor(() => {
      const previewCalls = fetchMock.mock.calls.filter(([u]) => u === '/api/preview');
      const lastBody = JSON.parse(String(previewCalls.at(-1)?.[1]?.body ?? '{}'));
      expect(lastBody.templateId).toBe('mobile_001');
      expect(lastBody.images).toEqual(['asset://slot-shot-2', 'asset://slot-shot-1']);
      expect(lastBody.slots).toEqual({});
    });

    // Verify new template's slot inputs show auto-filled persistent images in placeholders.
    const slotInputPlaceholders = Array.from(
      document.querySelectorAll('input[placeholder^="Auto: "]'),
    ).map((el) => (el as HTMLInputElement).placeholder);
    expect(slotInputPlaceholders).toContain('Auto: asset://slot-shot-1');
    expect(slotInputPlaceholders).toContain('Auto: asset://slot-shot-2');
  });
});
