package capture

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCaptureURL_RejectsBadSchemesAndInvalidOptions(t *testing.T) {
	badURLs := []string{
		"",
		"   ",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"data:text/html,<h1>hi</h1>",
		"ftp://example.com/file.png",
		"chrome://settings",
		"not-a-url",
		"http://",
		"https://",
	}

	for _, u := range badURLs {
		_, err := CaptureURL(context.Background(), "", CaptureOptions{URL: u})
		if err == nil {
			t.Errorf("CaptureURL(%q) expected error, got nil", u)
		}
		if errors.Is(err, ErrBrowserUnavailable) {
			t.Errorf("CaptureURL(%q) should fail URL validation, not ErrBrowserUnavailable: %v", u, err)
		}
	}

	badOpts := []CaptureOptions{
		{URL: "https://example.com", Viewport: "ultrawide"},
		{URL: "https://example.com", Width: 50, Height: 800},
		{URL: "https://example.com", Width: 1200, Height: 99},
		{URL: "https://example.com", Width: 4097, Height: 800},
		{URL: "https://example.com", Width: -10, Height: 800},
		{URL: "https://example.com", WaitMs: -1},
	}

	for _, opt := range badOpts {
		_, err := CaptureURL(context.Background(), "", opt)
		if err == nil {
			t.Errorf("CaptureURL(%+v) expected validation error, got nil", opt)
		}
	}
}

func TestCaptureURL_MissingBrowserAndUnreachableWS(t *testing.T) {
	// Ensure no local chromium binary is found on PATH.
	t.Setenv("PATH", t.TempDir())

	_, err := CaptureURL(context.Background(), "", CaptureOptions{
		URL: "http://example.com",
	})
	if err == nil {
		t.Fatal("expected error when CHROME_WS_URL is empty and no local browser exists")
	}
	if !errors.Is(err, ErrBrowserUnavailable) {
		t.Fatalf("expected ErrBrowserUnavailable, got %v", err)
	}
	if !strings.Contains(err.Error(), "CHROME_WS_URL") {
		t.Fatalf("expected error message to mention CHROME_WS_URL, got %q", err.Error())
	}

	// Simulate CHROME_WS_URL=ws://browserless:3000 when browserless isn't running by using a closed local port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedAddr := ln.Addr().String()
	ln.Close()

	for _, wsURL := range []string{"ws://" + closedAddr, "http://" + closedAddr} {
		start := time.Now()
		_, err := CaptureURL(context.Background(), wsURL, CaptureOptions{
			URL: "http://localhost:3000",
		})
		elapsed := time.Since(start)
		if !errors.Is(err, ErrBrowserUnavailable) {
			t.Fatalf("CaptureURL(%s) expected ErrBrowserUnavailable, got %v", wsURL, err)
		}
		if elapsed > 4*time.Second {
			t.Fatalf("CaptureURL(%s) took too long (%v) on unreachable endpoint", wsURL, elapsed)
		}
	}
}

func TestResolveViewportPresets(t *testing.T) {
	cases := []struct {
		opts      CaptureOptions
		wantW     int
		wantH     int
		wantError bool
	}{
		{opts: CaptureOptions{}, wantW: 1440, wantH: 900},
		{opts: CaptureOptions{Viewport: "desktop"}, wantW: 1440, wantH: 900},
		{opts: CaptureOptions{Viewport: "laptop"}, wantW: 1280, wantH: 800},
		{opts: CaptureOptions{Viewport: "mobile"}, wantW: 390, wantH: 844},
		{opts: CaptureOptions{Viewport: "mobile", Width: 430}, wantW: 430, wantH: 844},
		{opts: CaptureOptions{Width: 1024, Height: 768}, wantW: 1024, wantH: 768},
		{opts: CaptureOptions{Viewport: "unknown"}, wantError: true},
		{opts: CaptureOptions{Width: 99, Height: 800}, wantError: true},
		{opts: CaptureOptions{Width: 800, Height: 4097}, wantError: true},
	}

	for _, tc := range cases {
		w, h, err := resolveViewport(tc.opts)
		if tc.wantError {
			if err == nil {
				t.Errorf("resolveViewport(%+v) expected error, got %dx%d", tc.opts, w, h)
			}
			continue
		}
		if err != nil {
			t.Errorf("resolveViewport(%+v) unexpected error: %v", tc.opts, err)
			continue
		}
		if w != tc.wantW || h != tc.wantH {
			t.Errorf("resolveViewport(%+v) = %dx%d, want %dx%d", tc.opts, w, h, tc.wantW, tc.wantH)
		}
	}
}

type mockCDPRecord struct {
	mu                     sync.Mutex
	methods                []string
	navigatedURL           string
	deviceWidth            int64
	deviceHeight           int64
	emulatedMediaFeatures  map[string]string
	captureBeyondViewport  bool
	sawVersionEndpointCall bool
}

func TestCaptureURL_MockCDPServer(t *testing.T) {
	wantPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}

	t.Run("http discovery endpoint with mobile darkMode fullPage", func(t *testing.T) {
		rec := &mockCDPRecord{emulatedMediaFeatures: map[string]string{}}
		srv := newMockCDPServer(t, rec, wantPNG)
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		got, err := CaptureURL(ctx, srv.URL, CaptureOptions{
			URL:      "http://localhost:3000/dashboard",
			Viewport: "mobile",
			FullPage: true,
			DarkMode: true,
		})
		if err != nil {
			t.Fatalf("CaptureURL failed: %v", err)
		}
		if !bytes.Equal(got, wantPNG) {
			t.Fatalf("captured bytes = %x, want %x", got, wantPNG)
		}

		rec.mu.Lock()
		defer rec.mu.Unlock()
		if !rec.sawVersionEndpointCall {
			t.Fatal("expected HTTP discovery call to /json/version")
		}
		if rec.navigatedURL != "http://localhost:3000/dashboard" {
			t.Fatalf("navigatedURL = %q, want http://localhost:3000/dashboard", rec.navigatedURL)
		}
		if rec.deviceWidth != 390 || rec.deviceHeight != 844 {
			t.Fatalf("viewport = %dx%d, want 390x844", rec.deviceWidth, rec.deviceHeight)
		}
		if rec.emulatedMediaFeatures["prefers-color-scheme"] != "dark" {
			t.Fatalf("expected prefers-color-scheme=dark, got %+v", rec.emulatedMediaFeatures)
		}
		if !rec.captureBeyondViewport {
			t.Fatal("expected captureBeyondViewport=true for FullPage")
		}
	})

	t.Run("direct ws browserless endpoint with custom size", func(t *testing.T) {
		rec := &mockCDPRecord{emulatedMediaFeatures: map[string]string{}}
		srv := newMockCDPServer(t, rec, wantPNG)
		defer srv.Close()

		wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		got, err := CaptureURL(ctx, wsURL, CaptureOptions{
			URL:    "https://example.com",
			Width:  1024,
			Height: 768,
		})
		if err != nil {
			t.Fatalf("CaptureURL(ws) failed: %v", err)
		}
		if !bytes.Equal(got, wantPNG) {
			t.Fatalf("captured bytes = %x, want %x", got, wantPNG)
		}

		rec.mu.Lock()
		defer rec.mu.Unlock()
		if rec.sawVersionEndpointCall {
			t.Fatal("did not expect /json/version call for direct ws:// URL")
		}
		if rec.deviceWidth != 1024 || rec.deviceHeight != 768 {
			t.Fatalf("viewport = %dx%d, want 1024x768", rec.deviceWidth, rec.deviceHeight)
		}
		if rec.captureBeyondViewport {
			t.Fatal("did not expect captureBeyondViewport=true when FullPage is false")
		}
	})
}

func newMockCDPServer(t *testing.T, rec *mockCDPRecord, pngBytes []byte) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/version" {
			rec.mu.Lock()
			rec.sawVersionEndpointCall = true
			rec.mu.Unlock()
			wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/devtools/browser/test"
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"Browser":              "HeadlessChrome/124.0",
				"webSocketDebuggerUrl": wsURL,
			})
			return
		}
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			handleMockCDPWebSocket(t, w, r, rec, pngBytes)
			return
		}
		http.NotFound(w, r)
	}))
	return srv
}

func handleMockCDPWebSocket(t *testing.T, w http.ResponseWriter, r *http.Request, rec *mockCDPRecord, pngBytes []byte) {
	t.Helper()
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		http.Error(w, "missing websocket key", http.StatusBadRequest)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()

	h := sha1.New()
	_, _ = h.Write([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	accept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		return
	}
	if err := rw.Flush(); err != nil {
		return
	}

	var writeMu sync.Mutex
	sendJSON := func(v any) error {
		payload, err := json.Marshal(v)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeWSFrame(conn, 0x1, payload)
	}

	for {
		opcode, payload, err := readWSFrame(rw.Reader)
		if err != nil {
			return
		}
		if opcode == 0x8 {
			return
		}
		if opcode == 0x9 {
			writeMu.Lock()
			_ = writeWSFrame(conn, 0xA, payload)
			writeMu.Unlock()
			continue
		}
		if opcode != 0x1 {
			continue
		}

		var msg struct {
			ID        int64           `json:"id"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
			SessionID string          `json:"sessionId"`
		}
		if err := json.Unmarshal(payload, &msg); err != nil {
			return
		}

		rec.mu.Lock()
		rec.methods = append(rec.methods, msg.Method)
		rec.mu.Unlock()

		var result any = map[string]any{}
		switch msg.Method {
		case "Target.createTarget":
			result = map[string]any{"targetId": "target-1"}
		case "Target.attachToTarget":
			_ = sendJSON(map[string]any{
				"method": "Target.attachedToTarget",
				"params": map[string]any{
					"sessionId": "session-1",
					"targetInfo": map[string]any{
						"targetId": "target-1",
						"type":     "page",
						"attached": true,
					},
				},
			})
			result = map[string]any{"sessionId": "session-1"}
		case "Emulation.setDeviceMetricsOverride":
			var p struct {
				Width  int64 `json:"width"`
				Height int64 `json:"height"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			rec.mu.Lock()
			rec.deviceWidth = p.Width
			rec.deviceHeight = p.Height
			rec.mu.Unlock()
		case "Emulation.setEmulatedMedia":
			var p struct {
				Features []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"features"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			rec.mu.Lock()
			for _, f := range p.Features {
				rec.emulatedMediaFeatures[f.Name] = f.Value
			}
			rec.mu.Unlock()
		case "Runtime.enable":
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "Runtime.executionContextCreated",
				"params": map[string]any{
					"context": map[string]any{
						"id":     1,
						"origin": "http://localhost",
						"name":   "",
						"auxData": map[string]any{
							"isDefault": true,
							"frameId":   "frame-1",
						},
					},
				},
			})
		case "Page.getFrameTree":
			result = map[string]any{
				"frameTree": map[string]any{
					"frame": map[string]any{
						"id":       "frame-1",
						"loaderId": "loader-0",
						"url":      "about:blank",
					},
				},
			}
		case "Page.getLayoutMetrics":
			result = map[string]any{
				"layoutViewport":    map[string]any{"pageX": 0, "pageY": 0, "clientWidth": 390, "clientHeight": 844},
				"visualViewport":    map[string]any{"offsetX": 0, "offsetY": 0, "pageX": 0, "pageY": 0, "clientWidth": 390, "clientHeight": 844, "scale": 1},
				"contentSize":       map[string]any{"x": 0, "y": 0, "width": 390, "height": 1200},
				"cssLayoutViewport": map[string]any{"pageX": 0, "pageY": 0, "clientWidth": 390, "clientHeight": 844},
				"cssVisualViewport": map[string]any{"offsetX": 0, "offsetY": 0, "pageX": 0, "pageY": 0, "clientWidth": 390, "clientHeight": 844, "scale": 1},
				"cssContentSize":    map[string]any{"x": 0, "y": 0, "width": 390, "height": 1200},
			}
		case "Page.navigate":
			var p struct {
				URL string `json:"url"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			rec.mu.Lock()
			rec.navigatedURL = p.URL
			rec.mu.Unlock()
			result = map[string]any{
				"frameId":  "frame-1",
				"loaderId": "loader-1",
			}
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "Page.frameNavigated",
				"params": map[string]any{
					"frame": map[string]any{
						"id":       "frame-1",
						"loaderId": "loader-1",
						"url":      p.URL,
					},
				},
			})
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "DOM.documentUpdated",
				"params":    map[string]any{},
			})
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "Runtime.executionContextCreated",
				"params": map[string]any{
					"context": map[string]any{
						"id":     1,
						"origin": "http://localhost",
						"name":   "",
						"auxData": map[string]any{
							"isDefault": true,
							"frameId":   "frame-1",
						},
					},
				},
			})
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "Page.lifecycleEvent",
				"params": map[string]any{
					"frameId":   "frame-1",
					"loaderId":  "loader-1",
					"name":      "init",
					"timestamp": 1.0,
				},
			})
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "Page.loadEventFired",
				"params":    map[string]any{"timestamp": 1.1},
			})
			_ = sendJSON(map[string]any{
				"sessionId": msg.SessionID,
				"method":    "Page.frameStoppedLoading",
				"params":    map[string]any{"frameId": "frame-1"},
			})
		case "DOM.getDocument":
			result = map[string]any{
				"root": map[string]any{
					"nodeId":         1,
					"backendNodeId":  1,
					"nodeType":       9,
					"nodeName":       "#document",
					"childNodeCount": 1,
					"children": []map[string]any{
						{
							"nodeId":        2,
							"parentId":      1,
							"backendNodeId": 2,
							"nodeType":      1,
							"nodeName":      "BODY",
							"localName":     "body",
						},
					},
				},
			}
		case "DOM.querySelector":
			result = map[string]any{"nodeId": 2}
		case "DOM.describeNode":
			result = map[string]any{
				"node": map[string]any{
					"nodeId":        2,
					"backendNodeId": 2,
					"nodeType":      1,
					"nodeName":      "BODY",
					"localName":     "body",
				},
			}
		case "Runtime.evaluate":
			result = map[string]any{
				"result": map[string]any{
					"type":  "string",
					"value": "complete",
				},
			}
		case "Page.captureScreenshot":
			var p struct {
				CaptureBeyondViewport bool `json:"captureBeyondViewport"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			rec.mu.Lock()
			rec.captureBeyondViewport = p.CaptureBeyondViewport
			rec.mu.Unlock()
			result = map[string]any{
				"data": base64.StdEncoding.EncodeToString(pngBytes),
			}
		}

		reply := map[string]any{
			"id":     msg.ID,
			"result": result,
		}
		if msg.SessionID != "" {
			reply["sessionId"] = msg.SessionID
		}
		if err := sendJSON(reply); err != nil {
			return
		}
	}
}

func readWSFrame(r *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode := hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7f)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(r, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	return opcode, payload, nil
}

func writeWSFrame(w io.Writer, opcode byte, payload []byte) error {
	var header [10]byte
	header[0] = 0x80 | (opcode & 0x0f)
	n := len(payload)
	var hlen int
	switch {
	case n < 126:
		header[1] = byte(n)
		hlen = 2
	case n <= 0xffff:
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
		hlen = 4
	default:
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
		hlen = 10
	}
	if _, err := w.Write(header[:hlen]); err != nil {
		return fmt.Errorf("write ws header: %w", err)
	}
	if _, err := w.Write(payload); err != nil {
		return fmt.Errorf("write ws payload: %w", err)
	}
	return nil
}
