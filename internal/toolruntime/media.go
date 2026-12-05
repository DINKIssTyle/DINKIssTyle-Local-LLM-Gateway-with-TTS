package toolruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// MediaAttacher stores local or remote images for private per-user delivery in chat replies.
type MediaAttacher interface {
	AttachLocalImage(userID, path string, disallowedDirs []string) (string, error)
	AttachRemoteImage(ctx context.Context, userID, rawURL string) (string, error)
}

// DefaultMediaAttacher is used when ExecutionContext.Media is not explicitly set.
var DefaultMediaAttacher MediaAttacher

func registerMediaTools(registry *Registry) {
	schema, err := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Local image file path on the gateway host (e.g. a chart, diagram, or generated image file saved by a command).",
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
		Description: "Attach a local image file (such as a generated chart, diagram, or drawing) or a web image URL directly into the chat reply for the user. Provide either path or url. The server validates and stores the image privately and returns a markdown image link.",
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

		alt := strings.TrimSpace(caption)
		if alt == "" {
			alt = "첨부 이미지"
		}
		alt = strings.NewReplacer("[", "(", "]", ")", "\n", " ", "\r", " ").Replace(alt)
		markdown := fmt.Sprintf("![%s](%s)", alt, mediaURL)
		return Result{
			Content: fmt.Sprintf("Image attached successfully.\nMarkdown: %s\nInclude this markdown image in your final reply so the user can view it.", markdown),
			Meta: map[string]interface{}{
				"attached_image_url":     mediaURL,
				"attached_image_caption": alt,
			},
		}, nil
	})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
