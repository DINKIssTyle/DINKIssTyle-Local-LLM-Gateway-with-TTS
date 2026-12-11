package core

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	bundledata "dinkisstyle-chat/bundle"
)

const (
	supertonicMLXModelID       = "supertonic-3-mlx"
	supertonicMLXModelKey      = "tts:supertonic-mlx"
	supertonicMLXModelURL      = "https://huggingface.co/ambassadia/supertonic-3-mlx"
	supertonicMLXModelRevision = "5112afb02b455ebb00bc6bc3cb181d29d82a8cc3"
	supertonicMLXPackageURL    = "https://github.com/ambassadia/supertonic-3-mlx/archive/82e8d8e912791546d833fd6499e1d040c84fa593.zip"
	supertonicMLXRuntimeVer    = "supertonic-3-mlx-0.1.0-82e8d8e"
)

var supertonicMLXVoices = []string{"F1", "F2", "F3", "F4", "F5", "M1", "M2", "M3", "M4", "M5"}

func supertonicMLXSupported() bool {
	return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}

func supertonicMLXRuntimeDir() string {
	return joinAppDataPath(assetsDirName, runtimeDirName, supertonic3MLXDirName)
}

func supertonicMLXPythonPath() string {
	return filepath.Join(supertonicMLXRuntimeDir(), "venv", "bin", "python")
}

func supertonicMLXFiles() []string {
	return []string{
		"config.json",
		"unicode_indexer.json",
		"LICENSE",
		"weights/duration_predictor.safetensors",
		"weights/text_encoder.safetensors",
		"weights/vector_estimator.safetensors",
		"weights/vocoder.safetensors",
		"voice_styles/F1.json",
		"voice_styles/F2.json",
		"voice_styles/F3.json",
		"voice_styles/F4.json",
		"voice_styles/F5.json",
		"voice_styles/M1.json",
		"voice_styles/M2.json",
		"voice_styles/M3.json",
		"voice_styles/M4.json",
		"voice_styles/M5.json",
	}
}

func isSupertonicMLXRuntimeInstalled() bool {
	if !fileExists(supertonicMLXPythonPath()) {
		return false
	}
	data, err := os.ReadFile(filepath.Join(supertonicMLXRuntimeDir(), "installed"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == supertonicMLXRuntimeVer
}

func hasRequiredSupertonicMLXAssets(dir string) bool {
	if dir == "" {
		return false
	}
	for _, rel := range supertonicMLXFiles() {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(rel))) {
			return false
		}
	}
	return true
}

func getSupertonicMLXModelStatus() ManagedModelStatus {
	assetsDir := getWritableSupertonicMLXAssetsDir()
	if !supertonicMLXSupported() {
		return ManagedModelStatus{
			Key:         supertonicMLXModelKey,
			Kind:        "tts",
			DisplayName: "Supertonic 3 (MLX)",
			Provider:    "local",
			ModelID:     supertonicMLXModelID,
			Installed:   false,
			Active:      false,
			Status:      "unsupported",
			Message:     "Supertonic 3 MLX requires Apple Silicon macOS.",
			InstallDir:  assetsDir,
			DownloadURL: supertonicMLXModelURL,
			CanDownload: false,
		}
	}

	filesInstalled := hasRequiredSupertonicMLXAssets(assetsDir)
	runtimeInstalled := isSupertonicMLXRuntimeInstalled()
	installed := filesInstalled && runtimeInstalled

	status := "missing"
	message := "Supertonic 3 MLX assets are not installed yet."
	if filesInstalled && !runtimeInstalled {
		message = "Supertonic 3 MLX model files exist, but the Python MLX runtime is not installed yet."
	} else if installed {
		status = "ready"
		message = "Supertonic 3 MLX is installed and ready to use."
	}

	return ManagedModelStatus{
		Key:         supertonicMLXModelKey,
		Kind:        "tts",
		DisplayName: "Supertonic 3 (MLX)",
		Provider:    "local",
		ModelID:     supertonicMLXModelID,
		Installed:   installed,
		Active:      installed,
		Status:      status,
		Message:     message,
		InstallDir:  assetsDir,
		DownloadURL: supertonicMLXModelURL,
		CanDownload: true,
	}
}

func normalizeSupertonicMLXVoice(voice string) string {
	v := strings.TrimSpace(voice)
	if strings.HasSuffix(strings.ToLower(v), ".json") {
		v = v[:len(v)-5]
	}
	v = strings.ToUpper(v)
	if slices.Contains(supertonicMLXVoices, v) {
		return v
	}
	return "F1"
}

func normalizeSupertonicMLXLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if idx := strings.IndexAny(l, "-_"); idx > 0 {
		l = l[:idx]
	}
	if isValidLang(l) {
		return l
	}
	return "en"
}

func installSupertonicMLXDependencies() error {
	if !supertonicMLXSupported() {
		return fmt.Errorf("Supertonic 3 MLX requires Apple Silicon macOS")
	}
	uv, err := exec.LookPath("uv")
	if err != nil {
		home, _ := os.UserHomeDir()
		uv = filepath.Join(home, ".local", "bin", "uv")
		if !fileExists(uv) {
			return fmt.Errorf("Supertonic 3 MLX setup requires uv; install uv then download the model again")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if err := os.MkdirAll(supertonicMLXRuntimeDir(), 0755); err != nil {
		return fmt.Errorf("create Supertonic 3 MLX runtime directory: %w", err)
	}

	if !fileExists(supertonicMLXPythonPath()) {
		cmd := exec.CommandContext(ctx, uv, "venv", "--python", "3.12", filepath.Join(supertonicMLXRuntimeDir(), "venv"))
		var output limitedWorkerLog
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Supertonic 3 MLX venv creation failed: %w: %s", err, output.String())
		}
	}

	pkgSpec := fmt.Sprintf("supertonic-3-mlx @ %s", supertonicMLXPackageURL)
	cmd := exec.CommandContext(ctx, uv, "pip", "install", "--python", supertonicMLXPythonPath(), pkgSpec)
	var output limitedWorkerLog
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Supertonic 3 MLX runtime installation failed: %w: %s", err, output.String())
	}

	return os.WriteFile(filepath.Join(supertonicMLXRuntimeDir(), "installed"), []byte(supertonicMLXRuntimeVer), 0644)
}

type supertonicMLXWorker struct {
	cmd        *exec.Cmd
	input      io.WriteCloser
	output     *bufio.Reader
	log        limitedWorkerLog
	sampleRate int
}

type supertonicMLXWorkerReply struct {
	Ready      bool    `json:"ready"`
	Backend    string  `json:"backend,omitempty"`
	SampleRate int     `json:"sampleRate,omitempty"`
	PCMBase64  string  `json:"pcmBase64,omitempty"`
	Samples    int     `json:"samples,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
	Error      string  `json:"error,omitempty"`
}

var (
	supertonicMLXLock         sync.Mutex
	activeSupertonicMLXWorker *supertonicMLXWorker
)

func (w *supertonicMLXWorker) read(ctx context.Context, timeout time.Duration) (supertonicMLXWorkerReply, error) {
	type response struct {
		reply supertonicMLXWorkerReply
		err   error
	}
	ch := make(chan response, 1)
	go func() {
		line, err := w.output.ReadBytes('\n')
		var reply supertonicMLXWorkerReply
		if err == nil {
			err = json.Unmarshal(line, &reply)
		}
		ch <- response{reply, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case result := <-ch:
		if result.err != nil {
			return result.reply, fmt.Errorf("Supertonic 3 MLX worker: %w: %s", result.err, w.log.String())
		}
		if result.reply.Error != "" {
			return result.reply, fmt.Errorf("Supertonic 3 MLX: %s", result.reply.Error)
		}
		return result.reply, nil
	case <-ctx.Done():
		return supertonicMLXWorkerReply{}, ctx.Err()
	case <-timer.C:
		return supertonicMLXWorkerReply{}, fmt.Errorf("Supertonic 3 MLX inference timed out")
	}
}

func (w *supertonicMLXWorker) close() {
	if w == nil {
		return
	}
	if w.input != nil {
		_ = w.input.Close()
	}
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_ = w.cmd.Wait()
	}
}

func closeSupertonicMLXRuntime() {
	supertonicMLXLock.Lock()
	defer supertonicMLXLock.Unlock()
	if activeSupertonicMLXWorker != nil {
		activeSupertonicMLXWorker.close()
		activeSupertonicMLXWorker = nil
	}
}

func startSupertonicMLXWorker(ctx context.Context, python, modelDir, runtimeDir string) (*supertonicMLXWorker, error) {
	workerPath := filepath.Join(runtimeDir, "supertonic_mlx_worker.py")
	if err := bundledata.MaterializeSupertonicMLXWorker(workerPath); err != nil {
		return nil, err
	}

	worker := &supertonicMLXWorker{}
	worker.cmd = exec.Command(python, "-u", workerPath, "--model", modelDir)
	worker.cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "TOKENIZERS_PARALLELISM=false")
	worker.cmd.Stderr = &worker.log

	input, err := worker.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	worker.input = input

	output, err := worker.cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, err
	}
	worker.output = bufio.NewReaderSize(output, 1024*1024)

	if err := worker.cmd.Start(); err != nil {
		_ = input.Close()
		return nil, err
	}

	reply, err := worker.read(ctx, 120*time.Second)
	if err != nil || !reply.Ready {
		worker.close()
		return nil, fmt.Errorf("Supertonic 3 MLX startup failed: %v", err)
	}
	worker.sampleRate = reply.SampleRate
	if worker.sampleRate <= 0 {
		worker.sampleRate = 44100
	}
	return worker, nil
}

func runSupertonicMLXInference(ctx context.Context, text, lang, voice string, steps int, speed float32) ([]float32, int, error) {
	releaseMemory := supertonicMLXModelMemory.use()
	defer releaseMemory()

	supertonicMLXLock.Lock()
	defer supertonicMLXLock.Unlock()

	status := getSupertonicMLXModelStatus()
	if !status.Installed {
		return nil, 0, fmt.Errorf("Supertonic 3 MLX is not installed: %s", status.Message)
	}

	if activeSupertonicMLXWorker == nil {
		worker, err := startSupertonicMLXWorker(ctx, supertonicMLXPythonPath(), getWritableSupertonicMLXAssetsDir(), supertonicMLXRuntimeDir())
		if err != nil {
			return nil, 0, err
		}
		activeSupertonicMLXWorker = worker
	}

	if steps <= 0 {
		steps = 5
	} else if steps > 20 {
		steps = 20
	}
	speed = normalizeTTSSpeed(speed)

	payload := map[string]any{
		"text":  strings.TrimSpace(text),
		"voice": normalizeSupertonicMLXVoice(voice),
		"lang":  normalizeSupertonicMLXLang(lang),
		"steps": steps,
		"speed": speed,
	}
	line, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	line = append(line, '\n')

	if _, err := activeSupertonicMLXWorker.input.Write(line); err != nil {
		activeSupertonicMLXWorker.close()
		activeSupertonicMLXWorker = nil
		return nil, 0, fmt.Errorf("Supertonic 3 MLX write failed: %w", err)
	}

	reply, err := activeSupertonicMLXWorker.read(ctx, 120*time.Second)
	if err != nil {
		activeSupertonicMLXWorker.close()
		activeSupertonicMLXWorker = nil
		return nil, 0, err
	}

	samples, err := decodeFloat32PCMBase64(reply.PCMBase64)
	if err != nil {
		return nil, 0, err
	}
	sampleRate := reply.SampleRate
	if sampleRate <= 0 {
		sampleRate = activeSupertonicMLXWorker.sampleRate
	}
	if sampleRate <= 0 {
		sampleRate = 44100
	}
	return samples, sampleRate, nil
}
