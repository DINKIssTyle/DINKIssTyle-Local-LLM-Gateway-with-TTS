package core

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"dinkisstyle-chat/internal/chatharness"
)

var currentServerOS = func() string { return runtime.GOOS }

func isOMLXSupportedPlatform() bool {
	return currentServerOS() == "darwin"
}

func isMaskedLLMToken(token string) bool {
	t := strings.TrimSpace(token)
	return strings.HasPrefix(t, "***") || strings.HasSuffix(t, "...")
}

// applyLLMAuthHeaders applies provider-appropriate authentication headers.
// Anthropic uses x-api-key + anthropic-version; oMLX omits Authorization when
// no token is configured; LM Studio/OpenAI optionally falls back to lm-studio.
func applyLLMAuthHeaders(req *http.Request, mode, token string, allowLMStudioFallback bool) {
	if req == nil {
		return
	}
	normalizedMode := normalizeLLMMode(mode)
	cleaned := sanitizeLLMToken(token)
	if isMaskedLLMToken(cleaned) {
		cleaned = ""
	}
	switch normalizedMode {
	case "anthropic":
		chatharness.ApplyAnthropicHeaders(req, cleaned)
	case "omlx":
		if cleaned != "" {
			req.Header.Set("Authorization", "Bearer "+cleaned)
		}
	default:
		if cleaned != "" {
			req.Header.Set("Authorization", "Bearer "+cleaned)
		} else if allowLMStudioFallback {
			req.Header.Set("Authorization", "Bearer lm-studio")
		}
	}
}

var errOMLXAdminUnavailable = errors.New("oMLX admin API unavailable")

func fetchOMLXCatalog(ctx context.Context, endpoint, token string) ([]map[string]any, error) {
	endpoint = normalizeLLMEndpoint(endpoint)
	if models, err := fetchOMLXAdminModels(ctx, endpoint, token); err == nil {
		return models, nil
	}
	// Graceful fallback to OpenAI-compatible /v1/models when /admin/api/models is disabled or unavailable.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	applyLLMAuthHeaders(req, "omlx", token, false)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return parseOMLXModelListJSON(data)
}

func fetchOMLXAdminModels(ctx context.Context, endpoint, token string) ([]map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/admin/api/models", nil)
	if err != nil {
		return nil, err
	}
	applyLLMAuthHeaders(req, "omlx", token, false)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errOMLXAdminUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return parseOMLXModelListJSON(data)
}

func parseOMLXModelListJSON(data []byte) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, fmt.Errorf("empty oMLX model response")
	}
	var rawList []map[string]any
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(data, &rawList); err != nil {
			return nil, err
		}
	} else {
		var envelope struct {
			Data   []map[string]any `json:"data"`
			Models []map[string]any `json:"models"`
		}
		if err := json.Unmarshal(data, &envelope); err != nil {
			return nil, err
		}
		if envelope.Models != nil {
			rawList = envelope.Models
		} else {
			rawList = envelope.Data
		}
	}

	normalized := make([]map[string]any, 0, len(rawList))
	for _, item := range rawList {
		id := extractOMLXModelID(item)
		if id == "" {
			continue
		}
		copied := make(map[string]any, len(item)+4)
		for k, v := range item {
			copied[k] = v
		}
		copied["id"] = id
		copied["key"] = id
		rawDisplayName := ""
		if dn, ok := copied["display_name"].(string); ok && strings.TrimSpace(dn) != "" {
			rawDisplayName = strings.TrimSpace(dn)
		} else if name, ok := copied["name"].(string); ok && strings.TrimSpace(name) != "" {
			rawDisplayName = strings.TrimSpace(name)
		} else {
			rawDisplayName = id
		}
		copied["display_name"] = stripOMLXVendorPrefix(rawDisplayName)
		loaded := isOMLXModelLoaded(copied)
		copied["loaded"] = loaded
		if loaded {
			if _, hasInstances := copied["loaded_instances"]; !hasInstances {
				copied["loaded_instances"] = []any{map[string]any{"id": id}}
			}
		}
		if _, hasReasoning := copied["reasoning"]; !hasReasoning && modelLikelySupportsReasoning(id) {
			copied["reasoning"] = map[string]any{"supported": true, "options": []string{"off", "low", "medium", "high"}}
		}
		normalized = append(normalized, copied)
	}
	return normalized, nil
}

func stripOMLXVendorPrefix(name string) string {
	trimmed := strings.TrimSpace(name)
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 && idx < len(trimmed)-1 {
		return strings.TrimSpace(trimmed[idx+1:])
	}
	return trimmed
}

func extractOMLXModelID(item map[string]any) string {
	for _, field := range []string{"id", "model_id", "key", "name"} {
		if s, ok := item[field].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func isOMLXModelLoaded(item map[string]any) bool {
	for _, field := range []string{"loaded", "is_loaded", "active", "currently_loaded"} {
		if b, ok := item[field].(bool); ok && b {
			return true
		}
	}
	for _, field := range []string{"state", "status", "load_state"} {
		if s, ok := item[field].(string); ok {
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "loaded", "ready", "active", "resident":
				return true
			}
		}
	}
	if inst, ok := item["loaded_instances"].([]any); ok && len(inst) > 0 {
		return true
	}
	return false
}

func loadOMLXModel(ctx context.Context, modelID, endpoint, token string) error {
	endpoint = normalizeLLMEndpoint(endpoint)
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return fmt.Errorf("invalid model ID")
	}
	reqURL := endpoint + "/admin/api/models/" + url.PathEscape(modelID) + "/load"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	applyLLMAuthHeaders(req, "omlx", token, false)
	resp, err := (&http.Client{Timeout: 180 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errOMLXAdminUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("oMLX load HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func unloadOMLXModel(ctx context.Context, modelID, endpoint, token string) error {
	endpoint = normalizeLLMEndpoint(endpoint)
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return fmt.Errorf("invalid model ID")
	}
	reqURL := endpoint + "/admin/api/models/" + url.PathEscape(modelID) + "/unload"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	applyLLMAuthHeaders(req, "omlx", token, false)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("oMLX unload HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func ensureOMLXLoadedModel(ctx context.Context, model, endpoint, token string) (modelReady, error) {
	if err := ctx.Err(); err != nil {
		return modelReady{}, err
	}
	endpoint = normalizeLLMEndpoint(endpoint)
	token = sanitizeLLMToken(token)
	model = strings.TrimSpace(model)
	if model == "" || len(model) > 1024 {
		return modelReady{}, fmt.Errorf("invalid model ID")
	}

	models, err := fetchOMLXAdminModels(ctx, endpoint, token)
	if err != nil {
		if errors.Is(err, errOMLXAdminUnavailable) {
			// Admin API not available; let inference proceed directly via /v1/chat/completions.
			return modelReady{Model: model, InstanceID: model}, nil
		}
		return modelReady{}, err
	}
	for _, m := range models {
		id := extractOMLXModelID(m)
		if id == model && isOMLXModelLoaded(m) {
			return modelReady{Model: id, InstanceID: id}, nil
		}
	}

	key := sha256.Sum256([]byte("omlx\x00" + endpoint + "\x00" + token + "\x00" + model))
	modelEnsures.Lock()
	job := modelEnsures.jobs[key]
	if job == nil {
		if len(modelEnsures.jobs) >= 32 {
			modelEnsures.Unlock()
			return modelReady{}, fmt.Errorf("모델 준비 요청이 많습니다. 잠시 후 다시 시도하세요")
		}
		job = &modelEnsureJob{done: make(chan struct{})}
		modelEnsures.jobs[key] = job
		go func() {
			work, cancel := context.WithTimeout(context.Background(), 180*time.Second)
			defer cancel()
			loadErr := loadOMLXModel(work, model, endpoint, token)
			if errors.Is(loadErr, errOMLXAdminUnavailable) {
				loadErr = nil
			}
			if loadErr == nil {
				job.ready = modelReady{Model: model, InstanceID: model}
			}
			job.err = loadErr
			modelEnsures.Lock()
			delete(modelEnsures.jobs, key)
			close(job.done)
			modelEnsures.Unlock()
		}()
	}
	modelEnsures.Unlock()
	select {
	case <-ctx.Done():
		return modelReady{}, ctx.Err()
	case <-job.done:
		return job.ready, job.err
	}
}

func isOMLXModelCurrentlyLoaded(ctx context.Context, model, endpoint, token string) (loaded bool, known bool) {
	endpoint = normalizeLLMEndpoint(endpoint)
	token = sanitizeLLMToken(token)
	model = strings.TrimSpace(model)
	if model == "" {
		return true, false
	}
	models, err := fetchOMLXAdminModels(ctx, endpoint, token)
	if err != nil {
		return true, false
	}
	for _, m := range models {
		if extractOMLXModelID(m) == model {
			return isOMLXModelLoaded(m), true
		}
	}
	return false, false
}

func extractOMLXPromptProgress(chunk map[string]any) (float64, bool) {
	raw, ok := chunk["prompt_progress"].(map[string]any)
	if !ok || raw == nil {
		return 0, false
	}
	total, okTotal := omlxNumber(raw["total"])
	if !okTotal || total <= 0 {
		return 0, false
	}
	processed, _ := omlxNumber(raw["processed"])
	cache, _ := omlxNumber(raw["cache"])
	done := processed
	if done <= 0 && cache > 0 {
		done = cache
	}
	ratio := done / total
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	return ratio, true
}

func omlxNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}
