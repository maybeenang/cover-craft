package capture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

const (
	minViewportDim = 100
	maxViewportDim = 4096
	maxWaitMs      = 30000
	probeTimeout   = 3 * time.Second
	defaultTimeout = 30 * time.Second
)

// ErrBrowserUnavailable is returned when neither CHROME_WS_URL nor a local Chromium binary is reachable.
var ErrBrowserUnavailable = errors.New("browser unavailable")

// CaptureOptions configures live URL screenshot capture via CDP.
type CaptureOptions struct {
	URL      string `json:"url"`
	Viewport string `json:"viewport,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	FullPage bool   `json:"fullPage,omitempty"`
	WaitMs   int    `json:"waitMs,omitempty"`
	DarkMode bool   `json:"darkMode,omitempty"`
}

var viewportPresets = map[string][2]int{
	"desktop": {1440, 900},
	"laptop":  {1280, 800},
	"mobile":  {390, 844},
}

var localBrowserCandidates = []string{
	"chromium",
	"chromium-browser",
	"google-chrome",
}

// CaptureURL captures a PNG screenshot of an http(s):// page using either a remote Browserless/CDP
// endpoint (chromeWSURL) or, when chromeWSURL is empty, a locally installed Chromium binary.
func CaptureURL(ctx context.Context, chromeWSURL string, opts CaptureOptions) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	targetURL, err := validateTargetURL(opts.URL)
	if err != nil {
		return nil, err
	}

	width, height, err := resolveViewport(opts)
	if err != nil {
		return nil, err
	}

	if opts.WaitMs < 0 || opts.WaitMs > maxWaitMs {
		return nil, fmt.Errorf("waitMs %d out of range (0..%d)", opts.WaitMs, maxWaitMs)
	}

	runCtx := ctx
	var cancelTimeout context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancelTimeout = context.WithTimeout(ctx, defaultTimeout)
		defer cancelTimeout()
	}

	wsURL := strings.TrimSpace(chromeWSURL)
	var allocCtx context.Context
	var allocCancel context.CancelFunc
	usingRemote := wsURL != ""

	if usingRemote {
		isDirectWS, err := probeCDPEndpoint(runCtx, wsURL)
		if err != nil {
			return nil, err
		}
		var remoteOpts []chromedp.RemoteAllocatorOption
		if isDirectWS {
			remoteOpts = append(remoteOpts, chromedp.NoModifyURL)
		}
		allocCtx, allocCancel = chromedp.NewRemoteAllocator(runCtx, wsURL, remoteOpts...)
	} else {
		browserPath, err := findLocalBrowser()
		if err != nil {
			return nil, err
		}
		execOpts := append(chromedp.DefaultExecAllocatorOptions[:],
			chromedp.ExecPath(browserPath),
			chromedp.Headless,
			chromedp.DisableGPU,
			chromedp.NoSandbox,
			chromedp.WindowSize(width, height),
		)
		allocCtx, allocCancel = chromedp.NewExecAllocator(runCtx, execOpts...)
	}
	defer allocCancel()

	tabCtx, tabCancel := chromedp.NewContext(allocCtx)
	defer tabCancel()

	var navStarted bool
	var pngBuf []byte

	tasks := chromedp.Tasks{
		chromedp.EmulateViewport(int64(width), int64(height)),
	}
	if opts.DarkMode {
		tasks = append(tasks, emulation.SetEmulatedMedia().WithFeatures([]*emulation.MediaFeature{
			{Name: "prefers-color-scheme", Value: "dark"},
		}))
	}
	tasks = append(tasks,
		chromedp.ActionFunc(func(context.Context) error {
			navStarted = true
			return nil
		}),
		chromedp.Navigate(targetURL),
		chromedp.WaitReady("body", chromedp.ByQuery),
	)
	if opts.WaitMs > 0 {
		tasks = append(tasks, chromedp.Sleep(time.Duration(opts.WaitMs)*time.Millisecond))
	}
	if opts.FullPage {
		tasks = append(tasks, chromedp.FullScreenshot(&pngBuf, 100))
	} else {
		tasks = append(tasks, chromedp.CaptureScreenshot(&pngBuf))
	}

	if err := chromedp.Run(tabCtx, tasks); err != nil {
		if usingRemote && !navStarted {
			return nil, fmt.Errorf("%w: failed connecting to CHROME_WS_URL %q: %v (set CHROME_WS_URL or start browserless profile)", ErrBrowserUnavailable, wsURL, err)
		}
		return nil, fmt.Errorf("capture %q: %w", targetURL, err)
	}
	if len(pngBuf) == 0 {
		return nil, fmt.Errorf("capture %q: browser returned empty screenshot", targetURL)
	}
	return pngBuf, nil
}

func validateTargetURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("capture URL is empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid capture URL %q: %w", raw, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported capture URL scheme %q (only http and https are allowed)", u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("invalid capture URL %q: missing host", raw)
	}
	return u.String(), nil
}

func resolveViewport(opts CaptureOptions) (int, int, error) {
	preset := strings.ToLower(strings.TrimSpace(opts.Viewport))
	if preset == "" {
		preset = "desktop"
	}
	dims, ok := viewportPresets[preset]
	if !ok {
		return 0, 0, fmt.Errorf("unknown viewport preset %q (expected desktop, laptop, or mobile)", opts.Viewport)
	}

	if opts.Width < 0 || opts.Height < 0 {
		return 0, 0, fmt.Errorf("viewport dimensions %dx%d must be positive", opts.Width, opts.Height)
	}

	w, h := dims[0], dims[1]
	if opts.Width > 0 {
		w = opts.Width
	}
	if opts.Height > 0 {
		h = opts.Height
	}
	if w < minViewportDim || w > maxViewportDim || h < minViewportDim || h > maxViewportDim {
		return 0, 0, fmt.Errorf("viewport dimensions %dx%d out of range (%d..%d)", w, h, minViewportDim, maxViewportDim)
	}
	return w, h, nil
}

func probeCDPEndpoint(ctx context.Context, rawWSURL string) (bool, error) {
	u, err := url.Parse(rawWSURL)
	if err != nil {
		return false, fmt.Errorf("%w: invalid CHROME_WS_URL %q: %v (set CHROME_WS_URL or start browserless profile)", ErrBrowserUnavailable, rawWSURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "ws" && scheme != "wss" && scheme != "http" && scheme != "https" {
		return false, fmt.Errorf("%w: unsupported CHROME_WS_URL scheme %q (expected ws, wss, http, or https)", ErrBrowserUnavailable, u.Scheme)
	}
	if u.Host == "" {
		return false, fmt.Errorf("%w: invalid CHROME_WS_URL %q: missing host", ErrBrowserUnavailable, rawWSURL)
	}

	hostPort := u.Host
	if u.Port() == "" {
		switch scheme {
		case "wss", "https":
			hostPort = net.JoinHostPort(u.Hostname(), "443")
		default:
			hostPort = net.JoinHostPort(u.Hostname(), "80")
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	dialer := net.Dialer{Timeout: probeTimeout}
	conn, err := dialer.DialContext(probeCtx, "tcp", hostPort)
	if err != nil {
		return false, fmt.Errorf("%w: cannot reach CHROME_WS_URL %q (%v) — set CHROME_WS_URL or start browserless profile", ErrBrowserUnavailable, rawWSURL, err)
	}
	_ = conn.Close()

	return scheme == "ws" || scheme == "wss", nil
}

func findLocalBrowser() (string, error) {
	for _, name := range localBrowserCandidates {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%w: CHROME_WS_URL is not set and no local chromium/google-chrome binary was found (set CHROME_WS_URL or start browserless profile)", ErrBrowserUnavailable)
}
