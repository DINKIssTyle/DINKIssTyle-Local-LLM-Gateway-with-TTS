package core

import (
	"fmt"
	"os"
	"strings"

	"dinkisstyle-chat/internal/mcp"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func (a *App) UninstallManagedModel(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("empty model key")
	}
	if state, ok := getManagedDownloadState(key); ok && state.Active {
		return fmt.Errorf("cannot uninstall %s while download is in progress", key)
	}

	var installDir string
	var afterRemove func()

	switch key {
	case "tts:supertonic":
		unloadIdleTTS()
		installDir = getWritableTTSAssetsDir()

	case supertonicMLXModelKey:
		closeSupertonicMLXRuntime()
		installDir = getWritableSupertonicMLXAssetsDir()
		afterRemove = func() {
			_ = os.RemoveAll(supertonicMLXRuntimeDir())
		}

	case phononModelKeyKo, phononModelKeyEn, phononModelKeyJa:
		meta := phononModelCatalog[key]
		closePhononTTSRuntime()
		installDir = getWritablePhononTTSAssetsDir(meta.Lang)
		afterRemove = cleanupOrphanedPhononRuntime

	case libraTTSModelKey:
		closeLibraTTSRuntime()
		installDir = getWritableLibraTTSAssetsDir()
		afterRemove = func() {
			_ = os.RemoveAll(libraTTSRuntimeDir())
		}

	case "embedding:" + jevModelID:
		mcp.SetMemoryChoiceProvider(nil)
		installEmbeddingProvider(nil)
		clearEmbeddingRuntime()
		setEmbeddingRuntimeInfo(embeddingRuntimeInfo{
			Ready:   false,
			Backend: "",
			Message: "Embedding model uninstalled.",
		})
		installDir = getEmbeddingModelInstallDir(jevModelID)

	case onnxRerankerModelKey:
		onnxReranker.Close()
		installDir = getONNXRerankerInstallDir()
		afterRemove = func() {
			cfg := currentEmbeddingModelConfig()
			installJevChoiceProvider(getEmbeddingRuntime(), cfg.UseJevDecisions)
		}

	case "stt:" + defaultSTTModelID:
		closeWhisperSTTRuntime()
		installDir = getWritableSTTAssetsDir(defaultSTTModelID)
		afterRemove = cleanupOrphanedWhisperRuntime

	case "stt:" + mlxSTTModelID:
		closeWhisperSTTRuntime()
		installDir = getWritableSTTAssetsDir(mlxSTTModelID)
		afterRemove = cleanupOrphanedWhisperRuntime

	case "stt:" + qwenSTTModelID:
		closeQwenSTTRuntime()
		installDir = getWritableSTTAssetsDir(qwenSTTModelID)
		afterRemove = func() {
			_ = os.RemoveAll(qwenSTTRuntimeDir())
		}

	case "stt:" + cohereSTTModelIDNano:
		closeCohereSTTRuntime()
		installDir = getWritableSTTAssetsDir(cohereSTTModelIDNano)
		afterRemove = cleanupOrphanedCohereRuntime

	case "stt:" + cohereSTTModelIDFull:
		closeCohereSTTRuntime()
		installDir = getWritableSTTAssetsDir(cohereSTTModelIDFull)
		afterRemove = cleanupOrphanedCohereRuntime

	case "stt:" + kwsModelIDKo:
		closeKWSRuntime()
		installDir = getWritableSTTAssetsDir(kwsModelIDKo)
		afterRemove = cleanupOrphanedKWSRuntime

	case "stt:" + kwsModelIDEn:
		closeKWSRuntime()
		installDir = getWritableSTTAssetsDir(kwsModelIDEn)
		afterRemove = cleanupOrphanedKWSRuntime

	case "stt:" + kwsModelIDZhEn:
		closeKWSRuntime()
		installDir = getWritableSTTAssetsDir(kwsModelIDZhEn)
		afterRemove = cleanupOrphanedKWSRuntime

	default:
		return fmt.Errorf("unknown managed model key: %s", key)
	}

	if installDir != "" {
		if err := os.RemoveAll(installDir); err != nil {
			return fmt.Errorf("failed to remove %s: %w", key, err)
		}
	}
	if afterRemove != nil {
		afterRemove()
	}

	managedDownloadStore.mu.Lock()
	delete(managedDownloadStore.items, key)
	managedDownloadStore.mu.Unlock()

	if a != nil && a.ctx != nil {
		wruntime.EventsEmit(a.ctx, "managed-model-uninstalled", map[string]string{"key": key})
		wruntime.EventsEmit(a.ctx, "assets-ready")
	}
	return nil
}

func cleanupOrphanedWhisperRuntime() {
	if !isSTTModelInstalled(defaultSTTModelID) && !isSTTModelInstalled(mlxSTTModelID) {
		_ = os.RemoveAll(sttRuntimeDir())
	}
}

func cleanupOrphanedCohereRuntime() {
	if !isSTTModelInstalled(cohereSTTModelIDNano) && !isSTTModelInstalled(cohereSTTModelIDFull) {
		_ = os.RemoveAll(cohereSTTRuntimeDir())
	}
}

func cleanupOrphanedKWSRuntime() {
	if !isKWSModelInstalledFor(kwsModelIDKo) && !isKWSModelInstalledFor(kwsModelIDEn) && !isKWSModelInstalledFor(kwsModelIDZhEn) {
		_ = os.RemoveAll(kwsRuntimeDir())
	}
}
