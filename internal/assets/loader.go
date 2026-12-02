package assets

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/image/webp"
)

const (
	// DefaultMaxBytes is the default maximum accepted asset size (25 MiB).
	DefaultMaxBytes int64 = 25 * 1024 * 1024

	maxImagePixels int64 = 64 * 1024 * 1024
	maxRedirects         = 10
)

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// ResolvedImage contains a validated asset encoded as a data URI along with
// its detected MIME type, pixel dimensions, and raw bytes.
type ResolvedImage struct {
	DataURI  string `json:"dataUri"`
	MimeType string `json:"mimeType"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Raw      []byte `json:"-"`
}

// LoadOptions configures source resolution, network safety, and size limits for LoadSource.
type LoadOptions struct {
	AllowLocalFiles     bool
	AllowRemoteURL      bool
	AllowPrivateNetwork bool
	MaxBytes            int64
	ResolveAssetPath    func(id string) (string, error)
}

// LoadSource loads, validates, and decodes an image asset from a data URI,
// asset:// reference, local filesystem path, or http(s):// URL.
func LoadSource(ctx context.Context, src string, opts LoadOptions) (ResolvedImage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ResolvedImage{}, err
	}

	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return ResolvedImage{}, errors.New("asset source is empty")
	}

	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}

	var raw []byte
	var err error
	lower := strings.ToLower(trimmed)

	switch {
	case strings.HasPrefix(lower, "data:"):
		raw, err = readDataURI(trimmed, maxBytes)
	case strings.HasPrefix(lower, "asset://"):
		raw, err = readAssetRef(trimmed, opts, maxBytes)
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		if !opts.AllowRemoteURL {
			return ResolvedImage{}, errors.New("remote URLs are disabled")
		}
		raw, err = fetchRemote(ctx, trimmed, maxBytes, opts.AllowPrivateNetwork)
	case strings.HasPrefix(lower, "file://"):
		if !opts.AllowLocalFiles {
			return ResolvedImage{}, errors.New("local file paths are disabled")
		}
		raw, err = readFileURI(trimmed, maxBytes)
	default:
		if hasUnsupportedScheme(trimmed) {
			return ResolvedImage{}, errors.New("unsupported asset URI scheme")
		}
		if !opts.AllowLocalFiles {
			return ResolvedImage{}, errors.New("local file paths are disabled")
		}
		raw, err = readLocalFile(trimmed, maxBytes)
	}
	if err != nil {
		return ResolvedImage{}, err
	}

	return validateAndDecodeImage(raw, maxBytes)
}

func hasUnsupportedScheme(src string) bool {
	idx := strings.Index(src, "://")
	if idx <= 0 {
		return false
	}
	slash := strings.IndexByte(src, '/')
	return slash == -1 || idx < slash
}

func readAssetRef(src string, opts LoadOptions, maxBytes int64) ([]byte, error) {
	if opts.ResolveAssetPath == nil {
		return nil, errors.New("asset:// resolver is not configured")
	}
	id := strings.TrimSpace(src[len("asset://"):])
	if id == "" {
		return nil, errors.New("asset:// identifier is empty")
	}
	resolvedPath, err := opts.ResolveAssetPath(id)
	if err != nil {
		return nil, fmt.Errorf("resolve asset %q: %w", id, err)
	}
	if strings.TrimSpace(resolvedPath) == "" {
		return nil, fmt.Errorf("resolve asset %q: empty path", id)
	}
	return readLocalFile(resolvedPath, maxBytes)
}

func readFileURI(rawURI string, maxBytes int64) ([]byte, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return nil, fmt.Errorf("invalid file URI: %w", err)
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return nil, fmt.Errorf("unsupported file URI host %q", u.Host)
	}
	return readLocalFile(u.Path, maxBytes)
}

func readLocalFile(path string, maxBytes int64) ([]byte, error) {
	cleaned := filepath.Clean(path)
	info, err := os.Stat(cleaned)
	if err != nil {
		return nil, fmt.Errorf("stat asset %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("asset path %q is not a regular file", path)
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("asset exceeds max size of %d bytes", maxBytes)
	}

	f, err := os.Open(cleaned)
	if err != nil {
		return nil, fmt.Errorf("open asset %q: %w", path, err)
	}
	defer f.Close()

	return readLimited(f, maxBytes)
}

func readDataURI(uri string, maxBytes int64) ([]byte, error) {
	comma := strings.IndexByte(uri, ',')
	if comma < len("data:") {
		return nil, errors.New("malformed data URI")
	}
	meta := uri[len("data:"):comma]
	payload := uri[comma+1:]

	isBase64 := false
	for _, part := range strings.Split(meta, ";") {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			isBase64 = true
			break
		}
	}

	if isBase64 {
		// Reject clearly oversized base64 payloads before decoding.
		maxEncoded := ((maxBytes+2)/3)*4 + 1024
		if int64(len(payload)) > maxEncoded {
			return nil, fmt.Errorf("data URI exceeds max size of %d bytes", maxBytes)
		}
		cleaned := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, payload)
		raw, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(cleaned)
			if err != nil {
				return nil, fmt.Errorf("decode base64 data URI: %w", err)
			}
		}
		if int64(len(raw)) > maxBytes {
			return nil, fmt.Errorf("asset exceeds max size of %d bytes", maxBytes)
		}
		return raw, nil
	}

	decoded, err := url.PathUnescape(payload)
	if err != nil {
		return nil, fmt.Errorf("unescape data URI: %w", err)
	}
	if int64(len(decoded)) > maxBytes {
		return nil, fmt.Errorf("asset exceeds max size of %d bytes", maxBytes)
	}
	return []byte(decoded), nil
}

func fetchRemote(ctx context.Context, rawURL string, maxBytes int64, allowPrivate bool) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid remote URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, errors.New("remote URL missing host")
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy: nil, // Bypass ambient proxy vars so SSRF checks apply to the actual destination.
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivate {
				return dialer.DialContext(dialCtx, network, addr)
			}
			host, port, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				return nil, fmt.Errorf("invalid dial address %q: %w", addr, splitErr)
			}
			ipAddrs, lookupErr := net.DefaultResolver.LookupIPAddr(dialCtx, host)
			if lookupErr != nil {
				return nil, fmt.Errorf("resolve host %q: %w", host, lookupErr)
			}
			if len(ipAddrs) == 0 {
				return nil, fmt.Errorf("host %q resolved to no addresses", host)
			}
			for _, ipAddr := range ipAddrs {
				if isBlockedIP(ipAddr.IP) {
					return nil, fmt.Errorf("remote host %q resolves to blocked network address %s", host, ipAddr.IP.String())
				}
			}
			var lastErr error
			for _, ipAddr := range ipAddrs {
				ipHost := ipAddr.IP.String()
				if ipAddr.Zone != "" {
					ipHost = ipHost + "%" + ipAddr.Zone
				}
				conn, dialErr := dialer.DialContext(dialCtx, network, net.JoinHostPort(ipHost, port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
			}
			if !allowPrivate {
				if ip := net.ParseIP(req.URL.Hostname()); ip != nil && isBlockedIP(ip) {
					return fmt.Errorf("redirect target %s is a blocked network address", ip.String())
				}
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build remote request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch remote asset: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote server returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return nil, fmt.Errorf("remote asset exceeds max size of %d bytes", maxBytes)
	}

	return readLimited(resp.Body, maxBytes)
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsUnspecified() {
		return true
	}
	if cgnatPrefix.Contains(addr) {
		return true
	}
	if addr.Is4() && addr.As4()[0] == 0 {
		return true
	}
	return false
}

func readLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read asset bytes: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("asset exceeds max size of %d bytes", maxBytes)
	}
	return data, nil
}

func validateAndDecodeImage(raw []byte, maxBytes int64) (ResolvedImage, error) {
	if len(raw) == 0 {
		return ResolvedImage{}, errors.New("asset is empty")
	}
	if int64(len(raw)) > maxBytes {
		return ResolvedImage{}, fmt.Errorf("asset exceeds max size of %d bytes", maxBytes)
	}

	switch {
	case bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")):
		return decodeRaster(raw, "image/png", png.DecodeConfig, png.Decode)
	case len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF:
		return decodeRaster(raw, "image/jpeg", jpeg.DecodeConfig, jpeg.Decode)
	case len(raw) >= 12 && bytes.Equal(raw[0:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")):
		return decodeRaster(raw, "image/webp", webp.DecodeConfig, webp.Decode)
	case looksLikeXML(raw):
		w, h, err := parseAndValidateSVG(raw)
		if err != nil {
			return ResolvedImage{}, err
		}
		return ResolvedImage{
			DataURI:  encodeDataURI("image/svg+xml", raw),
			MimeType: "image/svg+xml",
			Width:    w,
			Height:   h,
			Raw:      raw,
		}, nil
	default:
		return ResolvedImage{}, errors.New("unsupported or invalid image format")
	}
}

func decodeRaster(
	raw []byte,
	mimeType string,
	decodeCfg func(io.Reader) (image.Config, error),
	decodeFull func(io.Reader) (image.Image, error),
) (ResolvedImage, error) {
	cfg, err := decodeCfg(bytes.NewReader(raw))
	if err != nil {
		return ResolvedImage{}, fmt.Errorf("decode %s header: %w", mimeType, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return ResolvedImage{}, fmt.Errorf("invalid %s dimensions %dx%d", mimeType, cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return ResolvedImage{}, fmt.Errorf("%s dimensions %dx%d exceed maximum pixel limit", mimeType, cfg.Width, cfg.Height)
	}
	if _, err := decodeFull(bytes.NewReader(raw)); err != nil {
		return ResolvedImage{}, fmt.Errorf("corrupt %s payload: %w", mimeType, err)
	}
	return ResolvedImage{
		DataURI:  encodeDataURI(mimeType, raw),
		MimeType: mimeType,
		Width:    cfg.Width,
		Height:   cfg.Height,
		Raw:      raw,
	}, nil
}

func encodeDataURI(mimeType string, raw []byte) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
}

func looksLikeXML(raw []byte) bool {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	trimmed = bytes.TrimSpace(trimmed)
	return len(trimmed) > 0 && trimmed[0] == '<'
}

func parseAndValidateSVG(raw []byte) (int, int, error) {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	dec.Strict = true
	dec.Entity = map[string]string{}

	var (
		seenRoot bool
		width    int
		height   int
	)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, fmt.Errorf("invalid SVG XML: %w", err)
		}

		switch t := tok.(type) {
		case xml.Directive:
			if strings.Contains(strings.ToUpper(string(t)), "ENTITY") {
				return 0, 0, errors.New("SVG external/internal ENTITY declarations are forbidden")
			}
		case xml.CharData:
			if !seenRoot && len(bytes.TrimSpace(t)) > 0 {
				return 0, 0, errors.New("unexpected character data before SVG root element")
			}
		case xml.StartElement:
			if !seenRoot {
				seenRoot = true
				if t.Name.Local != "svg" {
					return 0, 0, fmt.Errorf("expected <svg> root element, got <%s>", t.Name.Local)
				}
				if t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg" {
					return 0, 0, fmt.Errorf("unexpected SVG namespace %q", t.Name.Space)
				}
				var errDims error
				width, height, errDims = extractSVGDimensions(t.Attr)
				if errDims != nil {
					return 0, 0, errDims
				}
			}
			switch strings.ToLower(t.Name.Local) {
			case "script", "foreignobject", "animate", "animatetransform", "animatemotion", "set":
				return 0, 0, fmt.Errorf("SVG <%s> elements are forbidden", t.Name.Local)
			}
			for _, attr := range t.Attr {
				nameLower := strings.ToLower(attr.Name.Local)
				if strings.HasPrefix(nameLower, "on") {
					return 0, 0, fmt.Errorf("SVG event attribute %q is forbidden", attr.Name.Local)
				}
				switch nameLower {
				case "href", "xlink:href", "src", "action", "formaction":
					valNorm := normalizeSVGURI(attr.Value)
					if strings.HasPrefix(valNorm, "javascript:") ||
						strings.HasPrefix(valNorm, "vbscript:") ||
						strings.HasPrefix(valNorm, "data:text/html") {
						return 0, 0, errors.New("SVG script URI attributes are forbidden")
					}
				}
			}
		}
	}

	if !seenRoot {
		return 0, 0, errors.New("SVG document has no root element")
	}
	return width, height, nil
}

func normalizeSVGURI(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func extractSVGDimensions(attrs []xml.Attr) (int, int, error) {
	var (
		hasW, hasH bool
		w, h       int
		vbRaw      string
	)
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "width":
			val, ok, err := parseSVGLength(a.Value)
			if err != nil {
				return 0, 0, fmt.Errorf("invalid SVG width %q: %w", a.Value, err)
			}
			if ok {
				w, hasW = val, true
			}
		case "height":
			val, ok, err := parseSVGLength(a.Value)
			if err != nil {
				return 0, 0, fmt.Errorf("invalid SVG height %q: %w", a.Value, err)
			}
			if ok {
				h, hasH = val, true
			}
		case "viewBox":
			vbRaw = a.Value
		}
	}

	if (!hasW || !hasH) && strings.TrimSpace(vbRaw) != "" {
		vbW, vbH, err := parseSVGViewBox(vbRaw)
		if err != nil {
			return 0, 0, err
		}
		if !hasW && vbW > 0 {
			w = vbW
		}
		if !hasH && vbH > 0 {
			h = vbH
		}
	}
	return w, h, nil
}

func parseSVGLength(raw string) (int, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "auto") || strings.HasSuffix(s, "%") ||
		strings.HasSuffix(s, "em") || strings.HasSuffix(s, "rem") ||
		strings.HasSuffix(s, "ex") || strings.HasSuffix(s, "vw") || strings.HasSuffix(s, "vh") {
		return 0, false, nil
	}

	scale := 1.0
	for _, unit := range []struct {
		suffix string
		factor float64
	}{
		{"px", 1.0},
		{"pt", 96.0 / 72.0},
		{"pc", 16.0},
		{"in", 96.0},
		{"cm", 96.0 / 2.54},
		{"mm", 96.0 / 25.4},
	} {
		if strings.HasSuffix(strings.ToLower(s), unit.suffix) {
			s = strings.TrimSpace(s[:len(s)-len(unit.suffix)])
			scale = unit.factor
			break
		}
	}

	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false, errors.New("non-numeric length")
	}
	if v < 0 {
		return 0, false, errors.New("negative length")
	}
	px := int(math.Round(v * scale))
	if px <= 0 {
		return 0, false, nil
	}
	return px, true, nil
}

func parseSVGViewBox(raw string) (int, int, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || r == ','
	})
	if len(fields) != 4 {
		return 0, 0, fmt.Errorf("invalid SVG viewBox %q", raw)
	}
	var vals [4]float64
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, 0, fmt.Errorf("invalid SVG viewBox number %q", f)
		}
		vals[i] = v
	}
	if vals[2] < 0 || vals[3] < 0 {
		return 0, 0, errors.New("negative SVG viewBox dimensions")
	}
	return int(math.Round(vals[2])), int(math.Round(vals[3])), nil
}
