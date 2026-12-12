package core

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"dinkisstyle-chat/internal/mcp"
	"dinkisstyle-chat/internal/mediapipeworker"
)

type EmbeddingModelConfig struct {
	Provider        string `json:"provider"`
	ModelID         string `json:"modelId"`
	Enabled         bool   `json:"enabled"`
	UseJevDecisions bool   `json:"useJevDecisions"`
}

type ManagedModelStatus struct {
	Key            string  `json:"key"`
	Kind           string  `json:"kind"`
	DisplayName    string  `json:"displayName"`
	Provider       string  `json:"provider"`
	ModelID        string  `json:"modelId"`
	Backend        string  `json:"backend,omitempty"`
	Installed      bool    `json:"installed"`
	Active         bool    `json:"active"`
	Status         string  `json:"status"`
	RuntimeState   string  `json:"runtimeState,omitempty"`
	Message        string  `json:"message"`
	InstallDir     string  `json:"installDir"`
	DownloadURL    string  `json:"downloadUrl,omitempty"`
	DiskBytes      int64   `json:"diskBytes,omitempty"`
	EstimatedBytes int64   `json:"estimatedBytes,omitempty"`
	CanDownload    bool    `json:"canDownload"`
	CanUninstall   bool    `json:"canUninstall"`
	CanUpdate      bool    `json:"canUpdate"`
	Downloading    bool    `json:"downloading"`
	CurrentFile    string  `json:"currentFile,omitempty"`
	ProgressPct    float64 `json:"progressPct,omitempty"`
	ProgressText   string  `json:"progressText,omitempty"`
}

var embeddingConfig = defaultEmbeddingConfig()

func defaultEmbeddingConfig() EmbeddingModelConfig {
	return EmbeddingModelConfig{
		Provider:        "local",
		ModelID:         jevModelID,
		Enabled:         true,
		UseJevDecisions: true,
	}
}

func normalizeEmbeddingConfig(cfg EmbeddingModelConfig) EmbeddingModelConfig {
	if strings.TrimSpace(cfg.Provider) == "" {
		cfg.Provider = "local"
	}
	switch strings.TrimSpace(cfg.ModelID) {
	case "", "multilingual-e5-small":
		cfg.ModelID = jevModelID
	}
	return cfg
}

func getEmbeddingModelConfigPath(modelID string) string {
	return filepath.Join(getEmbeddingModelInstallDir(modelID), "model.json")
}

func getEmbeddingModelRequiredFiles(modelID string) []string {
	switch strings.TrimSpace(modelID) {
	case jevModelID:
		return []string{jevModelFile}
	default:
		return []string{"model.onnx"}
	}
}

func isEmbeddingModelInstalled(modelID string) bool {
	for _, name := range getEmbeddingModelRequiredFiles(modelID) {
		if _, err := os.Stat(filepath.Join(getEmbeddingModelInstallDir(modelID), name)); err != nil {
			return false
		}
	}
	return true
}

func getEmbeddingModelStatus(cfg EmbeddingModelConfig) ManagedModelStatus {
	cfg = normalizeEmbeddingConfig(cfg)
	installDir := getEmbeddingModelInstallDir(cfg.ModelID)
	installed := isEmbeddingModelInstalled(cfg.ModelID)
	rtInfo := getEmbeddingRuntimeInfo()

	status := "missing"
	message := "Model files are not installed yet."
	active := false
	rt := getEmbeddingRuntime()
	selected := rt != nil && rt.modelID == cfg.ModelID
	configured := currentEmbeddingModelConfig().ModelID == cfg.ModelID
	if installed && cfg.Enabled && rtInfo.Ready && selected && rt.IsUsable() {
		status = "ready"
		message = rtInfo.Message
		active = true
	} else if installed && cfg.Enabled && configured {
		status = "pending"
		message = rtInfo.Message
		if selected && !rt.IsUsable() {
			message = "Local embedding worker stopped. Activate or download the model again."
		}
	} else if installed {
		status = "installed"
		message = "Model files are installed but not enabled."
	} else if cfg.Enabled {
		status = "pending"
		message = "Enabled in settings, but model files are not installed yet."
	}

	displayName, downloadURL := cfg.ModelID, ""
	if cfg.ModelID == jevModelID {
		displayName, downloadURL = "EmbeddingGemma 2 (Local)", jevModelURL
	}
	backend := ""
	if selected {
		backend = rtInfo.Backend
	}
	return ManagedModelStatus{
		Key:         "embedding:" + cfg.ModelID,
		Kind:        "embedding",
		DisplayName: displayName,
		Provider:    cfg.Provider,
		ModelID:     cfg.ModelID,
		Backend:     backend,
		Installed:   installed,
		Active:      active,
		Status:      status,
		Message:     message,
		InstallDir:  installDir,
		DownloadURL: downloadURL,
		CanDownload: cfg.ModelID == jevModelID,
	}
}

func getTTSModelStatus() ManagedModelStatus {
	assetsDir := getTTSAssetsDir()
	installed := hasRequiredTTSAssets(assetsDir)
	status := "missing"
	message := "TTS assets are not installed yet."
	if installed {
		status = "ready"
		message = "TTS assets are installed and ready to use."
	}
	return ManagedModelStatus{
		Key:         "tts:supertonic",
		Kind:        "tts",
		DisplayName: "Supertonic 3",
		Provider:    "local",
		ModelID:     "supertonic-3",
		Installed:   installed,
		Active:      installed,
		Status:      status,
		Message:     message,
		InstallDir:  assetsDir,
		DownloadURL: "https://huggingface.co/Supertone/supertonic-3",
		CanDownload: true,
	}
}

func currentEmbeddingModelConfig() EmbeddingModelConfig {
	return normalizeEmbeddingConfig(embeddingConfig)
}

func applyEmbeddingRuntimeConfig() error {
	releaseMemory := embeddingModelMemory.use()
	defer releaseMemory()
	cfg := currentEmbeddingModelConfig()
	status := getEmbeddingModelStatus(cfg)
	if isONNXRerankerInstalled() {
		if err := onnxReranker.Load(); err != nil {
			log.Printf("[ONNX-Reranker] Startup load warning: %v", err)
		}
	}
	if status.Installed && cfg.Enabled {
		if rt := getEmbeddingRuntime(); rt != nil && rt.modelID == cfg.ModelID && getEmbeddingRuntimeInfo().Ready && rt.IsUsable() {
			installJevChoiceProvider(rt, cfg.UseJevDecisions)
			return nil
		}
		rt, info, err := loadEmbeddingRuntime(cfg)
		if err == nil {
			modelName := fmt.Sprintf("%s:%s", rt.modelID, rt.backend)
			err = mcp.ReindexStoredEmbeddings(modelName, func(text string) ([]float64, string, error) { return rt.Build(text, embeddingUsageDocument) }, embeddingProviderForRuntime(rt))
			if err != nil {
				rt.Close()
				info.Ready = false
				info.Message = "Previous embeddings preserved: " + err.Error()
				setEmbeddingRuntimeInfo(info)
				return err
			}
			setEmbeddingRuntime(rt)
			setEmbeddingRuntimeInfo(info)
			installJevChoiceProvider(rt, cfg.UseJevDecisions)
			return nil
		}
		setEmbeddingRuntimeInfo(info)
		return err
	}
	mcp.SetMemoryChoiceProvider(nil)
	installEmbeddingProvider(nil)
	clearEmbeddingRuntime()
	setEmbeddingRuntimeInfo(embeddingRuntimeInfo{
		Ready:   false,
		Backend: "",
		Message: "Embedding runtime is disabled.",
	})
	return nil
}

func (a *App) GetEmbeddingModelConfig() EmbeddingModelConfig {
	return currentEmbeddingModelConfig()
}

func (a *App) SetEmbeddingModelConfig(cfg EmbeddingModelConfig) error {
	a.serverMux.Lock()
	defer a.serverMux.Unlock()
	cfg = normalizeEmbeddingConfig(cfg)
	previous := embeddingConfig
	previousInfo := getEmbeddingRuntimeInfo()
	embeddingConfig = cfg
	if cfg.Enabled && !isEmbeddingModelInstalled(cfg.ModelID) {
		embeddingConfig = previous
		return fmt.Errorf("download the embedding model in model manager before activating it")
	}
	if err := applyEmbeddingRuntimeConfig(); err != nil {
		embeddingConfig = previous
		setEmbeddingRuntimeInfo(previousInfo)
		return err
	}
	a.saveConfig()
	return nil
}

func (a *App) GetManagedModels() []ManagedModelStatus {
	items := []ManagedModelStatus{
		getTTSModelStatus(),
		getSupertonicMLXModelStatus(),
		getLibraTTSModelStatus(),
		getPhononModelStatusFor(phononModelKeyKo),
		getPhononModelStatusFor(phononModelKeyEn),
		getPhononModelStatusFor(phononModelKeyJa),
		getEmbeddingModelStatus(EmbeddingModelConfig{Provider: "local", ModelID: jevModelID, Enabled: currentEmbeddingModelConfig().Enabled}),
		getONNXRerankerStatus(),
		getSTTModelStatusFor(defaultSTTModelID),
		getSTTModelStatusFor(mlxSTTModelID),
		getSTTModelStatusFor(qwenSTTModelID),
		getSTTModelStatusFor(cohereSTTModelIDNano),
		getSTTModelStatusFor(cohereSTTModelIDFull),
		getKWSModelStatusFor(kwsModelIDKo),
		getKWSModelStatusFor(kwsModelIDEn),
		getKWSModelStatusFor(kwsModelIDZhEn),
	}
	for i := range items {
		if state, ok := getManagedDownloadState(items[i].Key); ok {
			items[i].Downloading = state.Active
			if state.Active {
				items[i].CurrentFile = state.CurrentFile
				items[i].ProgressPct = state.ProgressPct
				items[i].ProgressText = state.Message
				items[i].Status = state.Status
				items[i].Message = state.Message
			} else if state.Finished && !state.Success {
				items[i].Status = "failed"
				items[i].Message = state.Message
			}
		}
		items[i].EstimatedBytes = estimatedManagedModelBytes(items[i].Key)
		if items[i].InstallDir != "" {
			items[i].DiskBytes = dirDiskUsageBytes(items[i].InstallDir)
		}
		items[i].CanUninstall = (items[i].Installed || items[i].DiskBytes > 0) && !items[i].Downloading
		items[i].CanUpdate = items[i].Installed && items[i].CanDownload && !items[i].Downloading
		items[i].RuntimeState = getManagedModelRuntimeState(items[i])
	}
	return items
}

func dirDiskUsageBytes(dir string) int64 {
	if strings.TrimSpace(dir) == "" {
		return 0
	}
	info, err := os.Stat(dir)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		return info.Size()
	}
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
		}
		return nil
	})
	return total
}

func estimatedManagedModelBytes(key string) int64 {
	switch key {
	case "tts:supertonic":
		return 265 << 20
	case supertonicMLXModelKey:
		return 420 << 20
	case libraTTSModelKey:
		return 1100 << 20
	case phononModelKeyKo, phononModelKeyEn, phononModelKeyJa:
		return 78 << 20
	case "embedding:" + jevModelID:
		return 440 << 20
	case onnxRerankerModelKey:
		return 280 << 20
	case "stt:" + defaultSTTModelID:
		return 210 << 20
	case "stt:" + mlxSTTModelID:
		return 1600 << 20
	case "stt:" + qwenSTTModelID:
		return 910 << 20
	case "stt:" + cohereSTTModelIDNano:
		return 915 << 20
	case "stt:" + cohereSTTModelIDFull:
		return 4300 << 20
	case "stt:" + kwsModelIDKo:
		return 15 << 20
	case "stt:" + kwsModelIDEn:
		return 15 << 20
	case "stt:" + kwsModelIDZhEn:
		return 17 << 20
	default:
		return 0
	}
}

func (a *App) GetModelsRootDir() string {
	return GetModelsRootDir()
}

func (a *App) EnsureModelsRootDir() (string, error) {
	root := GetModelsRootDir()
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	return root, nil
}

func (a *App) ExportEmbeddingModelManifest() (string, error) {
	cfg := currentEmbeddingModelConfig()
	installDir := getEmbeddingModelInstallDir(cfg.ModelID)
	if err := os.MkdirAll(installDir, 0755); err != nil {
		return "", err
	}
	manifest := map[string]interface{}{
		"provider":                  cfg.Provider,
		"model_id":                  cfg.ModelID,
		"required_files":            getEmbeddingModelRequiredFiles(cfg.ModelID),
		"optional_wrapper_manifest": embeddingWrapperManifestName,
		"wrapper_example": map[string]interface{}{
			"model_file":        embeddingWrapperModelName,
			"input_name":        "text",
			"output_name":       "embedding",
			"normalize_output":  true,
			"manifest_filename": embeddingWrapperManifestName,
		},
	}
	if cfg.ModelID == jevModelID {
		runtimeDescription := "MediaPipe 1.1.0 (Python 3.12)"
		if mediapipeworker.Supported {
			runtimeDescription = "MediaPipe Tasks C API 1.1.0"
		}
		manifest = map[string]interface{}{"provider": "local", "model_id": jevModelID, "download_url": jevModelURL, "required_files": getEmbeddingModelRequiredFiles(jevModelID), "download_files": map[string]string{jevModelFile: jevModelURL + "/resolve/main/" + jevModelFile}, "runtime": runtimeDescription, "dimension": 256, "api_key_required": false}
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", err
	}
	path := getEmbeddingModelConfigPath(cfg.ModelID)
	if err := os.WriteFile(path, raw, 0644); err != nil {
		return "", err
	}
	return path, nil
}
