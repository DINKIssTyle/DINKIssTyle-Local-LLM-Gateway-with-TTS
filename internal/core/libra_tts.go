package core

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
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
	libraTTSModelID       = "libra-tts"
	libraTTSModelKey      = "tts:libra-tts"
	libraTTSModelURL      = "https://huggingface.co/Ekam/Libra-TTS"
	libraTTSModelRevision = "a29b9e64155bffd08966f180502ca412cb358c92"
	libraTTSPackageURL    = "https://github.com/ekambrar100/Libra-TTS/archive/2642632179db91866041ba1a90d0988705217a09.zip"
	libraTTSRuntimeVer    = "libra-tts-0.1.1-2642632"
)

var (
	libraTTSVoices = []string{"nina", "sofia", "aliya", "maya", "omar", "jon", "bob", "sam"}
	libraTTSStyles = []string{
		"warm", "cheerful", "excited", "sad", "frightened", "calm",
		"serious", "wry", "tender", "whispering", "dramatic", "documentary",
	}
	libraTTSPaces = []string{"normal", "slow", "fast"}
	libraTTSLangs = []string{
		"ar", "bn", "de", "en", "es", "fr", "hi", "id",
		"it", "ja", "ko", "pa", "pt", "ru", "ur", "zh",
	}
)

func libraTTSUseMLX() bool {
	return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}

func libraTTSBackendName() string {
	if libraTTSUseMLX() {
		return "mlx"
	}
	return "onnx"
}

func libraTTSRuntimeDir() string {
	return joinAppDataPath(assetsDirName, runtimeDirName, libraTTSDirName)
}

func libraTTSPythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(libraTTSRuntimeDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(libraTTSRuntimeDir(), "venv", "bin", "python")
}

func libraTTSFiles() []string {
	files := []string{
		"config.json",
		"tokenizer.json",
		"LICENSE",
		"frontend/en_acronyms.txt",
		"frontend/en_lexicon.tsv",
		"frontend/zh_rare_tokens.json",
	}
	if libraTTSUseMLX() {
		return append(files, "model.safetensors", "codec.safetensors")
	}
	return append(files, "onnx/talker.onnx", "onnx/predictor.onnx", "onnx/decoder.onnx")
}

func isLibraTTSRuntimeInstalled() bool {
	if !fileExists(libraTTSPythonPath()) {
		return false
	}
	data, err := os.ReadFile(filepath.Join(libraTTSRuntimeDir(), "installed"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == libraTTSRuntimeVer
}

func hasRequiredLibraTTSAssets(dir string) bool {
	if dir == "" {
		return false
	}
	for _, rel := range libraTTSFiles() {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(rel))) {
			return false
		}
	}
	return true
}

func getLibraTTSModelStatus() ManagedModelStatus {
	assetsDir := getWritableLibraTTSAssetsDir()
	filesInstalled := hasRequiredLibraTTSAssets(assetsDir)
	runtimeInstalled := isLibraTTSRuntimeInstalled()
	installed := filesInstalled && runtimeInstalled

	status := "missing"
	message := "Libra-TTS assets are not installed yet."
	if filesInstalled && !runtimeInstalled {
		status = "missing"
		message = "Libra-TTS model files exist, but the Python runtime is not installed yet."
	} else if installed {
		status = "ready"
		if libraTTSUseMLX() {
			message = "Libra-TTS (MLX) is installed and ready to use."
		} else {
			message = "Libra-TTS (ONNX) is installed and ready to use."
		}
	}

	return ManagedModelStatus{
		Key:         libraTTSModelKey,
		Kind:        "tts",
		DisplayName: "Libra-TTS (0.3B)",
		Provider:    "local",
		ModelID:     libraTTSModelID,
		Installed:   installed,
		Active:      installed,
		Status:      status,
		Message:     message,
		InstallDir:  assetsDir,
		DownloadURL: libraTTSModelURL,
		CanDownload: true,
	}
}

func normalizeLibraVoice(voice string) string {
	v := strings.ToLower(strings.TrimSpace(voice))
	if slices.Contains(libraTTSVoices, v) {
		return v
	}
	return "nina"
}

func normalizeLibraStyle(style string) string {
	s := strings.ToLower(strings.TrimSpace(style))
	if slices.Contains(libraTTSStyles, s) {
		return s
	}
	return ""
}

func normalizeLibraPace(pace string) string {
	p := strings.ToLower(strings.TrimSpace(pace))
	if slices.Contains(libraTTSPaces, p) {
		return p
	}
	return "normal"
}

func normalizeLibraLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "" || l == "auto" {
		return "auto"
	}
	if idx := strings.IndexAny(l, "-_"); idx > 0 {
		l = l[:idx]
	}
	if slices.Contains(libraTTSLangs, l) {
		return l
	}
	return "auto"
}

func installLibraTTSDependencies() error {
	uv, err := exec.LookPath("uv")
	if err != nil {
		home, _ := os.UserHomeDir()
		uvName := "uv"
		if runtime.GOOS == "windows" {
			uvName = "uv.exe"
		}
		uv = filepath.Join(home, ".local", "bin", uvName)
		if !fileExists(uv) {
			return fmt.Errorf("Libra-TTS setup requires uv; install uv then download the model again")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	if err := os.MkdirAll(libraTTSRuntimeDir(), 0755); err != nil {
		return fmt.Errorf("create Libra-TTS runtime directory: %w", err)
	}

	if !fileExists(libraTTSPythonPath()) {
		cmd := exec.CommandContext(ctx, uv, "venv", "--python", "3.12", filepath.Join(libraTTSRuntimeDir(), "venv"))
		var output limitedWorkerLog
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Libra-TTS venv creation failed: %w: %s", err, output.String())
		}
	}

	// Prefer installing with Japanese frontend extra; fall back to base/onnx if pyopenjtalk build fails.
	primarySpec := fmt.Sprintf("libra-tts[onnx,ja] @ %s", libraTTSPackageURL)
	fallbackSpec := fmt.Sprintf("libra-tts[onnx] @ %s", libraTTSPackageURL)
	if libraTTSUseMLX() {
		primarySpec = fmt.Sprintf("libra-tts[ja] @ %s", libraTTSPackageURL)
		fallbackSpec = fmt.Sprintf("libra-tts @ %s", libraTTSPackageURL)
	}

	runPip := func(spec string) error {
		cmd := exec.CommandContext(ctx, uv, "pip", "install", "--python", libraTTSPythonPath(), spec)
		var output limitedWorkerLog
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%w: %s", err, output.String())
		}
		return nil
	}

	if err := runPip(primarySpec); err != nil {
		if fallbackErr := runPip(fallbackSpec); fallbackErr != nil {
			return fmt.Errorf("Libra-TTS runtime installation failed: %v (fallback: %v)", err, fallbackErr)
		}
	}

	return os.WriteFile(filepath.Join(libraTTSRuntimeDir(), "installed"), []byte(libraTTSRuntimeVer), 0644)
}

type libraTTSWorker struct {
	cmd        *exec.Cmd
	input      io.WriteCloser
	output     *bufio.Reader
	log        limitedWorkerLog
	sampleRate int
	backend    string
}

type libraTTSWorkerReply struct {
	Ready      bool    `json:"ready"`
	Backend    string  `json:"backend,omitempty"`
	SampleRate int     `json:"sampleRate,omitempty"`
	PCMBase64  string  `json:"pcmBase64,omitempty"`
	Samples    int     `json:"samples,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
	Error      string  `json:"error,omitempty"`
}

var (
	libraTTSLock         sync.Mutex
	activeLibraTTSWorker *libraTTSWorker
)

func (w *libraTTSWorker) read(ctx context.Context, timeout time.Duration) (libraTTSWorkerReply, error) {
	type response struct {
		reply libraTTSWorkerReply
		err   error
	}
	ch := make(chan response, 1)
	go func() {
		line, err := w.output.ReadBytes('\n')
		var reply libraTTSWorkerReply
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
			return result.reply, fmt.Errorf("Libra-TTS worker: %w: %s", result.err, w.log.String())
		}
		if result.reply.Error != "" {
			return result.reply, fmt.Errorf("Libra-TTS: %s", result.reply.Error)
		}
		return result.reply, nil
	case <-ctx.Done():
		return libraTTSWorkerReply{}, ctx.Err()
	case <-timer.C:
		return libraTTSWorkerReply{}, fmt.Errorf("Libra-TTS inference timed out")
	}
}

func (w *libraTTSWorker) close() {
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

func closeLibraTTSRuntime() {
	libraTTSLock.Lock()
	defer libraTTSLock.Unlock()
	if activeLibraTTSWorker != nil {
		activeLibraTTSWorker.close()
		activeLibraTTSWorker = nil
	}
}

func startLibraTTSWorker(ctx context.Context, python, modelDir, runtimeDir string, threads int) (*libraTTSWorker, error) {
	workerPath := filepath.Join(runtimeDir, "libra_tts_worker.py")
	if err := bundledata.MaterializeLibraTTSWorker(workerPath); err != nil {
		return nil, err
	}

	args := []string{"-u", workerPath, "--model", modelDir, "--backend", libraTTSBackendName()}
	if threads > 0 {
		args = append(args, "--threads", fmt.Sprintf("%d", threads))
	}

	worker := &libraTTSWorker{}
	worker.cmd = exec.Command(python, args...)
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
		return nil, fmt.Errorf("Libra-TTS startup failed: %v", err)
	}
	worker.sampleRate = reply.SampleRate
	if worker.sampleRate <= 0 {
		worker.sampleRate = 24000
	}
	worker.backend = reply.Backend
	return worker, nil
}

func decodeFloat32PCMBase64(encoded string) ([]float32, error) {
	if encoded == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode Libra-TTS PCM: %w", err)
	}
	if len(raw)%4 != 0 {
		return nil, fmt.Errorf("invalid Libra-TTS PCM byte length: %d", len(raw))
	}
	samples := make([]float32, len(raw)/4)
	for i := range samples {
		bits := binary.LittleEndian.Uint32(raw[i*4 : (i+1)*4])
		samples[i] = math.Float32frombits(bits)
	}
	return samples, nil
}

func runLibraTTSInference(ctx context.Context, text, lang, voice, style, pace string, threads int) ([]float32, int, error) {
	releaseMemory := libraTTSModelMemory.use()
	defer releaseMemory()

	libraTTSLock.Lock()
	defer libraTTSLock.Unlock()

	status := getLibraTTSModelStatus()
	if !status.Installed {
		return nil, 0, fmt.Errorf("Libra-TTS is not installed: %s", status.Message)
	}

	if activeLibraTTSWorker == nil {
		worker, err := startLibraTTSWorker(ctx, libraTTSPythonPath(), getWritableLibraTTSAssetsDir(), libraTTSRuntimeDir(), threads)
		if err != nil {
			return nil, 0, err
		}
		activeLibraTTSWorker = worker
	}

	payload := map[string]any{
		"text":  strings.TrimSpace(text),
		"voice": normalizeLibraVoice(voice),
		"style": normalizeLibraStyle(style),
		"pace":  normalizeLibraPace(pace),
		"lang":  normalizeLibraLang(lang),
	}
	line, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	line = append(line, '\n')

	if _, err := activeLibraTTSWorker.input.Write(line); err != nil {
		activeLibraTTSWorker.close()
		activeLibraTTSWorker = nil
		return nil, 0, fmt.Errorf("Libra-TTS write failed: %w", err)
	}

	reply, err := activeLibraTTSWorker.read(ctx, 180*time.Second)
	if err != nil {
		activeLibraTTSWorker.close()
		activeLibraTTSWorker = nil
		return nil, 0, err
	}

	samples, err := decodeFloat32PCMBase64(reply.PCMBase64)
	if err != nil {
		return nil, 0, err
	}
	sampleRate := reply.SampleRate
	if sampleRate <= 0 {
		sampleRate = activeLibraTTSWorker.sampleRate
	}
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	return samples, sampleRate, nil
}
