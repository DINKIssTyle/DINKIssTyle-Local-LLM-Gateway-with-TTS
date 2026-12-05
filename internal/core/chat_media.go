package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"dinkisstyle-chat/internal/toolruntime"
)

const (
	maxStoredChatMedia  = 200
	maxChatMediaBytes   = 15 * 1024 * 1024
	maxChatMediaHTMLBuf = 512 * 1024
)

var chatMedia = &chatMediaStore{}

func init() {
	toolruntime.DefaultMediaAttacher = chatMedia
}

type chatMediaStore struct {
	mu      sync.Mutex
	dirFunc func() string
}

func (s *chatMediaStore) dir() string {
	if s.dirFunc != nil {
		return s.dirFunc()
	}
	return filepath.Join(GetAppDataDir(), "chat_media")
}

func chatMediaOwnerPrefix(userID string) string {
	sum := sha256.Sum256([]byte("dkst-media:" + strings.TrimSpace(userID)))
	return hex.EncodeToString(sum[:6])
}

func isSafeChatMediaFileName(name string) bool {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".png", ".jpg", ".webp", ".gif", ".svg":
	default:
		return false
	}
	id := strings.TrimSuffix(name, ext)
	return isSafeScreenshotID(id)
}

func detectChatMediaType(data []byte) (contentType string, ext string, ok bool) {
	if len(data) == 0 {
		return "", "", false
	}
	sniffLen := len(data)
	if sniffLen > 512 {
		sniffLen = 512
	}
	detected := strings.ToLower(http.DetectContentType(data[:sniffLen]))
	switch {
	case strings.HasPrefix(detected, "image/png"):
		return "image/png", ".png", true
	case strings.HasPrefix(detected, "image/jpeg"):
		return "image/jpeg", ".jpg", true
	case strings.HasPrefix(detected, "image/webp"):
		return "image/webp", ".webp", true
	case strings.HasPrefix(detected, "image/gif"):
		return "image/gif", ".gif", true
	}
	trimmed := bytes.TrimSpace(data[:sniffLen])
	lowerHead := strings.ToLower(string(trimmed))
	if strings.HasPrefix(lowerHead, "<svg") || (strings.HasPrefix(lowerHead, "<?xml") && strings.Contains(lowerHead, "<svg")) {
		return "image/svg+xml", ".svg", true
	}
	return "", "", false
}

func chatMediaContentTypeByExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

func (s *chatMediaStore) SaveBytes(userID string, raw []byte) (string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", fmt.Errorf("authenticated user required to store image")
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("empty image data")
	}
	if len(raw) > maxChatMediaBytes {
		return "", fmt.Errorf("image exceeds maximum size of %d MB", maxChatMediaBytes/(1024*1024))
	}
	_, ext, ok := detectChatMediaType(raw)
	if !ok {
		return "", fmt.Errorf("unsupported image format (supported: PNG, JPEG, WebP, GIF, SVG)")
	}
	var token [12]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	fileName := chatMediaOwnerPrefix(userID) + "-" + hex.EncodeToString(token[:]) + ext

	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.dir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), raw, 0600); err != nil {
		return "", err
	}
	s.pruneLocked(dir)
	return "/api/chat-media/" + fileName, nil
}

func (s *chatMediaStore) pruneLocked(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= maxStoredChatMedia {
		return
	}
	type fileEntry struct {
		name string
		mod  int64
	}
	files := make([]fileEntry, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !isSafeChatMediaFileName(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, fileEntry{name: e.Name(), mod: info.ModTime().UnixNano()})
		}
	}
	if len(files) <= maxStoredChatMedia {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod < files[j].mod })
	for _, f := range files[:len(files)-maxStoredChatMedia] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}

func (s *chatMediaStore) Load(userID, fileName string) ([]byte, string, bool) {
	userID = strings.TrimSpace(userID)
	if userID == "" || !isSafeChatMediaFileName(fileName) || !strings.HasPrefix(fileName, chatMediaOwnerPrefix(userID)+"-") {
		return nil, "", false
	}
	raw, err := os.ReadFile(filepath.Join(s.dir(), fileName))
	if err != nil {
		return nil, "", false
	}
	return raw, chatMediaContentTypeByExt(filepath.Ext(fileName)), true
}

func (s *chatMediaStore) PurgeUser(userID string) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return
	}
	prefix := chatMediaOwnerPrefix(userID) + "-"
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.dir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, prefix) && isSafeChatMediaFileName(name) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func expandUserHomePath(rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if trimmed == "~" {
				return home
			}
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

func isPathUnderDisallowedDirs(targetPath string, disallowedDirs []string) bool {
	if len(disallowedDirs) == 0 {
		return false
	}
	cleanTarget := filepath.Clean(targetPath)
	resolvedTarget := cleanTarget
	if eval, err := filepath.EvalSymlinks(cleanTarget); err == nil {
		resolvedTarget = filepath.Clean(eval)
	}
	for _, rawDir := range disallowedDirs {
		dir := expandUserHomePath(rawDir)
		if dir == "" {
			continue
		}
		absDir, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		cleanDir := filepath.Clean(absDir)
		resolvedDir := cleanDir
		if eval, err := filepath.EvalSymlinks(cleanDir); err == nil {
			resolvedDir = filepath.Clean(eval)
		}
		for _, candidate := range []string{cleanTarget, resolvedTarget} {
			for _, blocked := range []string{cleanDir, resolvedDir} {
				if candidate == blocked || strings.HasPrefix(candidate, blocked+string(os.PathSeparator)) {
					return true
				}
			}
		}
	}
	return false
}

func (s *chatMediaStore) AttachLocalImage(userID, rawPath string, disallowedDirs []string) (string, error) {
	expanded := expandUserHomePath(rawPath)
	if expanded == "" {
		return "", fmt.Errorf("image path is required")
	}
	absPath, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("resolve image path: %w", err)
	}
	if isPathUnderDisallowedDirs(absPath, disallowedDirs) {
		return "", fmt.Errorf("access to path is disallowed by user security settings")
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("cannot read image file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("path is a directory, not an image file")
	}
	if info.Size() > maxChatMediaBytes {
		return "", fmt.Errorf("image file exceeds maximum size of %d MB", maxChatMediaBytes/(1024*1024))
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return "", fmt.Errorf("read image file: %w", err)
	}
	return s.SaveBytes(userID, raw)
}

func isBlockedRemoteIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// Carrier-grade NAT 100.64.0.0/10
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true
		}
	}
	return false
}

func validateRemoteImageURL(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid image URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("only http:// and https:// image URLs are supported")
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("blocked image host: %s", host)
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedRemoteIP(ip) {
		return nil, fmt.Errorf("blocked private or loopback IP address")
	}
	return parsed, nil
}

func newSSRFSafeImageHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %s", host)
			}
			for _, ipAddr := range ips {
				if isBlockedRemoteIP(ipAddr.IP) {
					return nil, fmt.Errorf("blocked connection to non-public IP %s", ipAddr.IP.String())
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			_, err := validateRemoteImageURL(req.URL.String())
			return err
		},
	}
}

var (
	metaTagRe    = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	metaAttrRe   = regexp.MustCompile(`(?i)([a-zA-Z0-9_:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
)

func extractPreviewImageFromHTML(baseURL *url.URL, htmlBody []byte) string {
	matches := metaTagRe.FindAllString(string(htmlBody), 200)
	var fallback string
	for _, tag := range matches {
		attrs := map[string]string{}
		for _, m := range metaAttrRe.FindAllStringSubmatch(tag, -1) {
			key := strings.ToLower(strings.TrimSpace(m[1]))
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			attrs[key] = strings.TrimSpace(html.UnescapeString(val))
		}
		prop := strings.ToLower(attrs["property"])
		name := strings.ToLower(attrs["name"])
		content := strings.TrimSpace(attrs["content"])
		if content == "" {
			continue
		}
		if prop == "og:image" || prop == "og:image:secure_url" || name == "og:image" {
			if resolved := resolveRelativeURL(baseURL, content); resolved != "" {
				return resolved
			}
		}
		if fallback == "" && (name == "twitter:image" || prop == "twitter:image" || name == "twitter:image:src") {
			fallback = resolveRelativeURL(baseURL, content)
		}
	}
	return fallback
}

func resolveRelativeURL(base *url.URL, ref string) string {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func (s *chatMediaStore) AttachRemoteImage(ctx context.Context, userID, rawURL string) (string, error) {
	return s.attachRemoteImageDepth(ctx, userID, rawURL, 0)
}

func (s *chatMediaStore) attachRemoteImageDepth(ctx context.Context, userID, rawURL string, depth int) (string, error) {
	parsed, err := validateRemoteImageURL(rawURL)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")

	client := newSSRFSafeImageHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download image failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("image URL returned HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxChatMediaBytes+1))
	if err != nil {
		return "", fmt.Errorf("read remote image: %w", err)
	}
	if len(raw) > maxChatMediaBytes {
		return "", fmt.Errorf("remote image exceeds maximum size of %d MB", maxChatMediaBytes/(1024*1024))
	}

	if _, _, ok := detectChatMediaType(raw); ok {
		return s.SaveBytes(userID, raw)
	}

	// If the LLM passed a webpage URL instead of a direct image URL, try its og:image/twitter:image once.
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if depth == 0 && (strings.Contains(ct, "text/html") || strings.Contains(strings.ToLower(http.DetectContentType(raw)), "text/html")) {
		htmlSlice := raw
		if len(htmlSlice) > maxChatMediaHTMLBuf {
			htmlSlice = htmlSlice[:maxChatMediaHTMLBuf]
		}
		if previewURL := extractPreviewImageFromHTML(resp.Request.URL, htmlSlice); previewURL != "" {
			return s.attachRemoteImageDepth(ctx, userID, previewURL, depth+1)
		}
		return "", fmt.Errorf("URL returned an HTML page without an og:image/twitter:image preview; pass a direct image URL")
	}
	return "", fmt.Errorf("URL did not return a supported image (content-type: %s)", strings.TrimSpace(resp.Header.Get("Content-Type")))
}

func handleChatMedia() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		if userID == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/api/chat-media/")
		raw, contentType, ok := chatMedia.Load(userID, name)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store, private")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if contentType == "image/svg+xml" {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		}
		_, _ = w.Write(raw)
	}
}

func buildMissingAttachedImagesMarkdown(answer string, items []attachedScreenshot) string {
	if len(items) == 0 {
		return ""
	}
	seen := map[string]bool{}
	var parts []string
	for _, item := range items {
		if item.URL == "" || seen[item.URL] || strings.Contains(answer, item.URL) {
			continue
		}
		seen[item.URL] = true
		alt := strings.TrimSpace(item.Caption)
		if alt == "" {
			alt = "첨부 이미지"
		}
		alt = strings.NewReplacer("[", "(", "]", ")", "\n", " ", "\r", " ").Replace(alt)
		parts = append(parts, fmt.Sprintf("![%s](%s)", alt, item.URL))
	}
	return strings.Join(parts, "\n\n")
}
