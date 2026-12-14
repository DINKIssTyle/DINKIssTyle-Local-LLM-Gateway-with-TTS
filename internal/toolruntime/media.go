package toolruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	maxInlineChatFileBytes = 24 * 1024
	defaultInlineFileLines = 200
	maxInlineFileLines     = 400
)

// MediaAttacher stores local or remote images for private per-user delivery in chat replies.
type MediaAttacher interface {
	AttachLocalImage(userID, path string, disallowedDirs []string) (string, error)
	AttachRemoteImage(ctx context.Context, userID, rawURL string) (string, error)
}

// DefaultMediaAttacher is used when ExecutionContext.Media is not explicitly set.
var DefaultMediaAttacher MediaAttacher

func registerMediaTools(registry *Registry) {
	registerAttachImageTool(registry)
	registerShowFileInChatTool(registry)
}

func registerAttachImageTool(registry *Registry) {
	schema, err := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Local image file path on the gateway host (any existing photo/image or generated chart/diagram, e.g. ~/Desktop/image.jpg).",
			},
			"url": map[string]any{
				"type":        "string",
				"description": "Direct http:// or https:// URL of an image found on the web (or a webpage URL with an og:image preview).",
			},
			"caption": map[string]any{
				"type":        "string",
				"description": "Optional short description shown as the image alt text.",
			},
		},
	})
	if err != nil {
		return
	}

	_ = registry.Register(Definition{
		Name:        "attach_image",
		Description: "Attach any local image file (PNG, JPEG, WebP, GIF, SVG — existing files on the host or generated charts/diagrams) or a web image URL directly into the chat reply so the user sees it in the chat window instead of opening a desktop viewer app on the host. Provide either path or url.",
		InputSchema: schema,
		Metadata:    Metadata{Category: "media", ReadOnly: true, ParallelSafe: true},
	}, func(ctx context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
		media := execCtx.Media
		if media == nil {
			media = DefaultMediaAttacher
		}
		if media == nil {
			return Result{IsError: true, Content: "Image attachment service is unavailable."}, fmt.Errorf("media attacher unavailable")
		}
		var args struct {
			Path      string `json:"path"`
			FilePath  string `json:"file_path"`
			ImagePath string `json:"image_path"`
			URL       string `json:"url"`
			ImageURL  string `json:"image_url"`
			Caption   string `json:"caption"`
			Alt       string `json:"alt"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil {
			return Result{IsError: true, Content: fmt.Sprintf("Invalid arguments: %v", err)}, &ArgumentError{Tool: "attach_image", Cause: err}
		}

		localPath := firstNonEmpty(args.Path, args.FilePath, args.ImagePath)
		remoteURL := firstNonEmpty(args.URL, args.ImageURL)
		caption := firstNonEmpty(args.Caption, args.Alt)

		// If the model put an http(s) URL into path, treat it as url.
		if remoteURL == "" && (strings.HasPrefix(strings.ToLower(localPath), "http://") || strings.HasPrefix(strings.ToLower(localPath), "https://")) {
			remoteURL = localPath
			localPath = ""
		}

		if localPath == "" && remoteURL == "" {
			err := fmt.Errorf("either path or url is required")
			return Result{IsError: true, Content: "Provide either a local file path (path) or an http/https image URL (url)."}, &ArgumentError{Tool: "attach_image", Cause: err}
		}
		if localPath != "" && remoteURL != "" {
			err := fmt.Errorf("provide either path or url, not both")
			return Result{IsError: true, Content: "Provide only one of path or url."}, &ArgumentError{Tool: "attach_image", Cause: err}
		}

		var mediaURL string
		var attachErr error
		if localPath != "" {
			mediaURL, attachErr = media.AttachLocalImage(execCtx.UserID, localPath, execCtx.DisallowedDirectories)
		} else {
			mediaURL, attachErr = media.AttachRemoteImage(ctx, execCtx.UserID, remoteURL)
		}
		if attachErr != nil {
			return Result{IsError: true, Content: attachErr.Error()}, attachErr
		}

		alt := sanitizeMarkdownAlt(caption, "첨부 이미지")
		markdown := fmt.Sprintf("![%s](%s)", alt, mediaURL)
		return Result{
			Content: fmt.Sprintf("Image attached successfully.\nMarkdown: %s\nInclude this markdown image in your final reply so the user can view it directly in the chat window.", markdown),
			Meta: map[string]interface{}{
				"attached_image_url":     mediaURL,
				"attached_image_caption": alt,
			},
		}, nil
	})
}

func registerShowFileInChatTool(registry *Registry) {
	schema, err := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Local file path on the gateway host to display directly in the chat window (e.g. ~/Desktop/image.jpg, ~/Documents/notes.md, ./config.json).",
			},
			"caption": map[string]any{
				"type":        "string",
				"description": "Optional short label or caption for the displayed file or image.",
			},
			"max_lines": map[string]any{
				"type":        "integer",
				"description": "Optional maximum lines to return for text/code/markdown files (default 200, max 400).",
				"minimum":     1,
				"maximum":     maxInlineFileLines,
			},
		},
		"required": []string{"path"},
	})
	if err != nil {
		return
	}

	_ = registry.Register(Definition{
		Name:        "show_file_in_chat",
		Description: "Display a local file from the gateway host directly inside the chat window instead of opening it in a desktop app on the computer. Automatically attaches image files (PNG, JPEG, WebP, GIF, SVG) as chat images and returns formatted content for chat-displayable text, markdown, code, JSON, YAML, CSV, HTML, or log files. Always prefer this over launching host viewer apps (open, xdg-open, start, Preview, TextEdit) unless the user explicitly asks to open the file in an app on the host computer.",
		InputSchema: schema,
		Metadata:    Metadata{Category: "media", ReadOnly: true, ParallelSafe: true},
	}, func(ctx context.Context, execCtx ExecutionContext, arguments json.RawMessage) (Result, error) {
		var args struct {
			Path     string `json:"path"`
			FilePath string `json:"file_path"`
			Caption  string `json:"caption"`
			Alt      string `json:"alt"`
			MaxLines int    `json:"max_lines"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil {
			return Result{IsError: true, Content: fmt.Sprintf("Invalid arguments: %v", err)}, &ArgumentError{Tool: "show_file_in_chat", Cause: err}
		}

		rawPath := firstNonEmpty(args.Path, args.FilePath)
		if rawPath == "" {
			err := fmt.Errorf("path is required")
			return Result{IsError: true, Content: "Provide a local file path (path)."}, &ArgumentError{Tool: "show_file_in_chat", Cause: err}
		}

		expanded := expandToolHomePath(rawPath)
		absPath, err := filepath.Abs(expanded)
		if err != nil {
			return Result{IsError: true, Content: fmt.Sprintf("Failed to resolve file path: %v", err)}, err
		}
		if isToolPathDisallowed(absPath, execCtx.DisallowedDirectories) {
			err := fmt.Errorf("access to path is disallowed by user security settings")
			return Result{IsError: true, Content: err.Error()}, err
		}

		info, err := os.Stat(absPath)
		if err != nil {
			return Result{IsError: true, Content: fmt.Sprintf("Cannot access file %q: %v", rawPath, err)}, err
		}
		if info.IsDir() {
			err := fmt.Errorf("path is a directory, not a file")
			return Result{IsError: true, Content: fmt.Sprintf("%q is a directory, not a file.", rawPath)}, err
		}

		file, err := os.Open(absPath)
		if err != nil {
			return Result{IsError: true, Content: fmt.Sprintf("Cannot open file %q: %v", rawPath, err)}, err
		}
		defer file.Close()

		var headBuf [512]byte
		nHead, readHeadErr := io.ReadFull(file, headBuf[:])
		if readHeadErr != nil && readHeadErr != io.EOF && readHeadErr != io.ErrUnexpectedEOF {
			return Result{IsError: true, Content: fmt.Sprintf("Cannot read file %q: %v", rawPath, readHeadErr)}, readHeadErr
		}
		head := headBuf[:nHead]
		ext := strings.ToLower(filepath.Ext(absPath))
		baseName := filepath.Base(absPath)
		caption := firstNonEmpty(args.Caption, args.Alt)

		if isChatDisplayableImage(head, ext) {
			media := execCtx.Media
			if media == nil {
				media = DefaultMediaAttacher
			}
			if media == nil {
				return Result{IsError: true, Content: "Image attachment service is unavailable."}, fmt.Errorf("media attacher unavailable")
			}
			mediaURL, attachErr := media.AttachLocalImage(execCtx.UserID, absPath, execCtx.DisallowedDirectories)
			if attachErr != nil {
				return Result{IsError: true, Content: attachErr.Error()}, attachErr
			}
			alt := sanitizeMarkdownAlt(caption, baseName)
			markdown := fmt.Sprintf("![%s](%s)", alt, mediaURL)
			return Result{
				Content: fmt.Sprintf("File %q (%d bytes) attached as a chat image.\nMarkdown: %s\nInclude this markdown image in your final reply so the user sees it directly in the chat window. Do NOT open it in a desktop viewer app on the host.", baseName, info.Size(), markdown),
				Meta: map[string]interface{}{
					"attached_image_url":     mediaURL,
					"attached_image_caption": alt,
					"displayed_file_kind":    "image",
				},
			}, nil
		}

		// Read up to maxInlineChatFileBytes+1 bytes (reusing already-read head).
		var raw []byte
		raw = append(raw, head...)
		if len(raw) <= maxInlineChatFileBytes {
			remaining := int64(maxInlineChatFileBytes + 1 - len(raw))
			rest, readErr := io.ReadAll(io.LimitReader(file, remaining))
			if readErr != nil {
				return Result{IsError: true, Content: fmt.Sprintf("Cannot read file %q: %v", rawPath, readErr)}, readErr
			}
			raw = append(raw, rest...)
		}

		truncatedByBytes := len(raw) > maxInlineChatFileBytes
		if truncatedByBytes {
			raw = trimIncompleteUTF8Suffix(raw[:maxInlineChatFileBytes])
		}

		if !isChatDisplayableText(raw, ext) {
			mimeType := "application/octet-stream"
			if len(head) > 0 {
				mimeType = http.DetectContentType(head)
			}
			return Result{
				Content: fmt.Sprintf(
					"File %q (%d bytes, type: %s) cannot be rendered directly inside the chat window.\n"+
						"Do NOT open this file with a desktop application on the gateway host (such as open, xdg-open, start, or computer_launch_app) unless the user explicitly asked to open it on the host computer.\n"+
						"Inform the user that this format cannot be displayed directly in chat, and offer to extract/summarize its text if possible or ask if they want it opened on the host computer.",
					baseName, info.Size(), mimeType,
				),
				Meta: map[string]interface{}{
					"displayed_file_kind": "unsupported",
				},
			}, nil
		}

		maxLines := args.MaxLines
		if maxLines <= 0 {
			maxLines = defaultInlineFileLines
		}
		if maxLines > maxInlineFileLines {
			maxLines = maxInlineFileLines
		}

		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		lines := strings.Split(text, "\n")
		truncatedByLines := false
		if len(lines) > maxLines {
			lines = lines[:maxLines]
			truncatedByLines = true
		}
		displayText := strings.Join(lines, "\n")
		truncated := truncatedByBytes || truncatedByLines

		var formatted string
		if ext == ".md" || ext == ".markdown" {
			formatted = displayText
		} else {
			lang := codeFenceLanguageForExt(ext)
			fence := safeCodeFence(displayText)
			formatted = fmt.Sprintf("%s%s\n%s\n%s", fence, lang, displayText, fence)
		}

		truncationNote := ""
		if truncated {
			truncationNote = fmt.Sprintf("\n(Truncated to %d lines / %d bytes out of %d total bytes.)", len(lines), len(raw), info.Size())
		}

		return Result{
			Content: fmt.Sprintf(
				"File %q (%d bytes) loaded for direct display in the chat window.%s\n"+
					"Present the content below directly in your reply so the user can view it in chat. Do NOT open it in a desktop app on the host.\n\n%s",
				baseName, info.Size(), truncationNote, formatted,
			),
			Meta: map[string]interface{}{
				"displayed_file_kind": "text",
				"displayed_file_name": baseName,
			},
		}, nil
	})
}

func sanitizeMarkdownAlt(caption, fallback string) string {
	alt := strings.TrimSpace(caption)
	if alt == "" {
		alt = strings.TrimSpace(fallback)
	}
	if alt == "" {
		alt = "첨부 이미지"
	}
	return strings.NewReplacer("[", "(", "]", ")", "\n", " ", "\r", " ").Replace(alt)
}

func isChatDisplayableImage(head []byte, ext string) bool {
	if len(head) > 0 {
		detected := strings.ToLower(http.DetectContentType(head))
		if strings.HasPrefix(detected, "image/png") ||
			strings.HasPrefix(detected, "image/jpeg") ||
			strings.HasPrefix(detected, "image/webp") ||
			strings.HasPrefix(detected, "image/gif") {
			return true
		}
		trimmed := strings.ToLower(string(bytes.TrimSpace(head)))
		if strings.HasPrefix(trimmed, "<svg") || (strings.HasPrefix(trimmed, "<?xml") && strings.Contains(trimmed, "<svg")) {
			return true
		}
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg":
		return true
	default:
		return false
	}
}

func isChatDisplayableText(data []byte, ext string) bool {
	if bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	if len(data) == 0 {
		return isKnownTextExt(ext) || ext == ""
	}
	if !utf8.Valid(data) {
		return false
	}
	if isKnownBinaryExt(ext) {
		return false
	}
	return true
}

func isKnownBinaryExt(ext string) bool {
	switch ext {
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".hwp", ".hwpx",
		".zip", ".tar", ".gz", ".bz2", ".xz", ".7z", ".rar", ".dmg", ".pkg", ".iso",
		".mp3", ".wav", ".m4a", ".flac", ".ogg", ".aac",
		".mp4", ".mov", ".mkv", ".avi", ".webm",
		".exe", ".dll", ".so", ".dylib", ".bin", ".wasm", ".class", ".jar",
		".ttf", ".otf", ".woff", ".woff2", ".ico", ".icns", ".bmp", ".tiff", ".tif", ".heic", ".heif",
		".sqlite", ".db":
		return true
	default:
		return false
	}
}

func isKnownTextExt(ext string) bool {
	return codeFenceLanguageForExt(ext) != "" || ext == ".md" || ext == ".markdown" || ext == ".txt" || ext == ".log"
}

func codeFenceLanguageForExt(ext string) string {
	switch ext {
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".xml":
		return "xml"
	case ".html", ".htm":
		return "html"
	case ".css":
		return "css"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".ts", ".tsx":
		return "typescript"
	case ".jsx":
		return "jsx"
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".rb":
		return "ruby"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	case ".swift":
		return "swift"
	case ".c", ".h":
		return "c"
	case ".cpp", ".cc", ".cxx", ".hpp":
		return "cpp"
	case ".cs":
		return "csharp"
	case ".php":
		return "php"
	case ".sh", ".bash", ".zsh":
		return "bash"
	case ".sql":
		return "sql"
	case ".toml":
		return "toml"
	case ".ini", ".conf", ".cfg", ".env":
		return "ini"
	case ".csv", ".tsv":
		return "csv"
	case ".diff", ".patch":
		return "diff"
	case ".txt", ".log":
		return "text"
	default:
		return ""
	}
}

func safeCodeFence(content string) string {
	fence := "```"
	for strings.Contains(content, fence) {
		fence += "`"
	}
	return fence
}

func trimIncompleteUTF8Suffix(b []byte) []byte {
	for len(b) > 0 && !utf8.Valid(b) {
		// Trim at most 3 trailing bytes of a split multi-byte UTF-8 rune.
		if len(b) >= 4 && utf8.Valid(b[:len(b)-3]) {
			b = b[:len(b)-1]
			continue
		}
		if len(b) <= 3 {
			b = b[:len(b)-1]
			continue
		}
		break
	}
	return b
}

func expandToolHomePath(rawPath string) string {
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

func isToolPathDisallowed(targetPath string, disallowedDirs []string) bool {
	if len(disallowedDirs) == 0 {
		return false
	}
	cleanTarget := filepath.Clean(targetPath)
	resolvedTarget := cleanTarget
	if eval, err := filepath.EvalSymlinks(cleanTarget); err == nil {
		resolvedTarget = filepath.Clean(eval)
	}
	for _, rawDir := range disallowedDirs {
		dir := expandToolHomePath(rawDir)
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

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
