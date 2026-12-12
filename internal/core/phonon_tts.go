package core

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	bundledata "dinkisstyle-chat/bundle"
)

const (
	phononModelKeyKo         = "tts:phonon-40m-ko"
	phononModelKeyEn         = "tts:phonon-40m-en"
	phononModelKeyJa         = "tts:phonon-40m-ja"
	phononVoicesRepoURL      = "https://huggingface.co/gradium/phonon-voices"
	phononVoicesRepoRevision = "bedb08b99d9e5470eb17fc0005b0049c7e54f748"
	phononRuntimeVer         = "ptts-0.8.5"
)

type phononVoicePreset struct {
	Name     string `json:"name"`
	Gender   string `json:"gender"`
	Filename string `json:"filename"`
}

type phononModelMeta struct {
	Key         string
	ModelID     string
	Lang        string
	DisplayName string
	RepoURL     string
	Revision    string
	Voices      []phononVoicePreset
}

var phononModelCatalog = map[string]phononModelMeta{
	phononModelKeyKo: {
		Key:         phononModelKeyKo,
		ModelID:     "phonon-40m-ko",
		Lang:        "ko",
		DisplayName: "Phonon 40M (KO)",
		RepoURL:     "https://huggingface.co/gradium/phonon-40m-ko",
		Revision:    "465cbb073b089036a411a2b4884be569ef59cc3d",
		Voices: []phononVoicePreset{
			{Name: "Yerin", Gender: "female", Filename: "voices/m53CDWnTOObw46D8.safetensors"},
			{Name: "Mijin", Gender: "female", Filename: "voices/H0WjBRkRqKpzxPh5.safetensors"},
			{Name: "Hyesun", Gender: "female", Filename: "voices/HCTEsoihszkrGi2w.safetensors"},
			{Name: "Hyunwoo", Gender: "male", Filename: "voices/6IV9sp4Tw1mEQxLL.safetensors"},
			{Name: "Jinwoo", Gender: "male", Filename: "voices/aQtjZAz2UFAnBlsT.safetensors"},
			{Name: "Kyungmin", Gender: "male", Filename: "voices/QXVwBfAKlTCQJyrp.safetensors"},
		},
	},
	phononModelKeyEn: {
		Key:         phononModelKeyEn,
		ModelID:     "phonon-40m-en",
		Lang:        "en",
		DisplayName: "Phonon 40M (EN)",
		RepoURL:     "https://huggingface.co/gradium/phonon-40m-en",
		Revision:    "7f272ab628805f627d4551034d9b7be3555723e9",
		Voices: []phononVoicePreset{
			{Name: "Zoey", Gender: "female", Filename: "voices/NbpkqMVS3CJeq2j8.safetensors"},
			{Name: "Juniper", Gender: "female", Filename: "voices/NIWIOv5vTi5eRMj8.safetensors"},
			{Name: "Everly", Gender: "female", Filename: "voices/vjFyp2BcCyTlUmYb.safetensors"},
			{Name: "Harper", Gender: "female", Filename: "voices/4SZHfMpw-p46Ywgs.safetensors"},
			{Name: "Hadley", Gender: "female", Filename: "voices/bXwrkHhURL1VFJdG.safetensors"},
			{Name: "Delia", Gender: "female", Filename: "voices/nGzMHMPAWGaJFHOo.safetensors"},
		},
	},
	phononModelKeyJa: {
		Key:         phononModelKeyJa,
		ModelID:     "phonon-40m-ja",
		Lang:        "ja",
		DisplayName: "Phonon 40M (JA)",
		RepoURL:     "https://huggingface.co/gradium/phonon-40m-ja",
		Revision:    "3836dd92b398740fa098b4f1339adb057fa64a4a",
		Voices: []phononVoicePreset{
			{Name: "Yui", Gender: "female", Filename: "voices/hbEXKABK1hUi4NQZ.safetensors"},
			{Name: "Rina", Gender: "female", Filename: "voices/NzvUwgIwDOX0yHRH.safetensors"},
			{Name: "Haruka", Gender: "female", Filename: "voices/DKEh7gWf5QisCWB8.safetensors"},
			{Name: "Kenji", Gender: "male", Filename: "voices/P9Jm4SxNHyfNo00n.safetensors"},
			{Name: "Takumi", Gender: "male", Filename: "voices/X4bPnlXBXoWuBrEY.safetensors"},
			{Name: "Haruto", Gender: "male", Filename: "voices/oTELpIPLXz0V1T0X.safetensors"},
		},
	},
}

func phononModelKeyForLang(lang string) string {
	switch normalizePhononLang(lang) {
	case "ko":
		return phononModelKeyKo
	case "ja":
		return phononModelKeyJa
	default:
		return phononModelKeyEn
	}
}

func normalizePhononLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if idx := strings.IndexAny(l, "-_"); idx > 0 {
		l = l[:idx]
	}
	switch l {
	case "ko", "en", "ja":
		return l
	default:
		return "en"
	}
}

func normalizePhononDevice(device string) string {
	switch strings.ToLower(strings.TrimSpace(device)) {
	case "webgpu", "gpu":
		return "webgpu"
	case "cpu":
		return "cpu"
	default:
		return "auto"
	}
}

func normalizePhononVoice(voice string) string {
	v := strings.TrimSpace(voice)
	if v == "" {
		return "default"
	}
	return v
}

func phononTTSRuntimeDir() string {
	return joinAppDataPath(assetsDirName, runtimeDirName, "phonon-tts")
}

func phononTTSPythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(phononTTSRuntimeDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(phononTTSRuntimeDir(), "venv", "bin", "python")
}

func phononCheckpointFiles() []string {
	return []string{
		"config.json",
		"tokenizer.json",
		"model.q8.gguf",
		"default-voice.safetensors",
	}
}

func isPhononRuntimeInstalled() bool {
	if !fileExists(phononTTSPythonPath()) {
		return false
	}
	data, err := os.ReadFile(filepath.Join(phononTTSRuntimeDir(), "installed"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == phononRuntimeVer
}

func hasRequiredPhononModelFiles(lang string) bool {
	dir := getWritablePhononTTSAssetsDir(lang)
	for _, rel := range phononCheckpointFiles() {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(rel))) {
			return false
		}
	}
	return true
}

func isAnyPhononModelInstalled() bool {
	return hasRequiredPhononModelFiles("ko") ||
		hasRequiredPhononModelFiles("en") ||
		hasRequiredPhononModelFiles("ja")
}

func getPhononModelStatusFor(key string) ManagedModelStatus {
	meta, ok := phononModelCatalog[key]
	if !ok {
		return ManagedModelStatus{Key: key, Kind: "tts", Status: "missing"}
	}
	assetsDir := getWritablePhononTTSAssetsDir(meta.Lang)
	filesInstalled := hasRequiredPhononModelFiles(meta.Lang)
	runtimeInstalled := isPhononRuntimeInstalled()
	// On-device WebGPU/WASM works with checkpoint files alone; server CPU also needs ptts venv.
	installed := filesInstalled

	status := "missing"
	message := fmt.Sprintf("%s is not installed yet (requires Hugging Face token after accepting CC BY-NC 4.0 terms).", meta.DisplayName)
	if filesInstalled && !runtimeInstalled {
		status = "ready"
		message = fmt.Sprintf("%s model files ready (On-Device WebGPU/CPU ready; re-download to install server CPU ptts runtime).", meta.DisplayName)
	} else if filesInstalled && runtimeInstalled {
		status = "ready"
		message = fmt.Sprintf("%s is installed (Server CPU & On-Device WebGPU/CPU ready).", meta.DisplayName)
	}

	return ManagedModelStatus{
		Key:         meta.Key,
		Kind:        "tts",
		DisplayName: meta.DisplayName,
		Provider:    "local",
		ModelID:     meta.ModelID,
		Installed:   installed,
		Active:      installed,
		Status:      status,
		Message:     message,
		InstallDir:  assetsDir,
		DownloadURL: meta.RepoURL,
		CanDownload: true,
	}
}

func resolveHuggingFaceToken(app *App) (token string, source string) {
	if app != nil {
		if t := strings.TrimSpace(app.huggingFaceToken); t != "" {
			return t, "config"
		}
	}
	if t := strings.TrimSpace(os.Getenv("HF_TOKEN")); t != "" {
		return t, "env"
	}
	if t := strings.TrimSpace(os.Getenv("HUGGING_FACE_HUB_TOKEN")); t != "" {
		return t, "env"
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		tokenPath := filepath.Join(home, ".cache", "huggingface", "token")
		if raw, err := os.ReadFile(tokenPath); err == nil {
			if t := strings.TrimSpace(string(raw)); t != "" {
				return t, "hf-cache"
			}
		}
	}
	return "", ""
}

type HuggingFaceTokenStatus struct {
	Configured bool   `json:"configured"`
	Source     string `json:"source"`
	Masked     string `json:"masked,omitempty"`
}

func maskToken(token string) string {
	if len(token) <= 8 {
		if token == "" {
			return ""
		}
		return "****"
	}
	return token[:4] + "…" + token[len(token)-4:]
}

func (a *App) GetHuggingFaceTokenStatus() HuggingFaceTokenStatus {
	token, source := resolveHuggingFaceToken(a)
	return HuggingFaceTokenStatus{
		Configured: token != "",
		Source:     source,
		Masked:     maskToken(token),
	}
}

func (a *App) SetHuggingFaceToken(token string) HuggingFaceTokenStatus {
	a.serverMux.Lock()
	a.huggingFaceToken = strings.TrimSpace(token)
	a.serverMux.Unlock()
	a.saveConfig()
	return a.GetHuggingFaceTokenStatus()
}

func buildPhononDownloadSpecs(meta phononModelMeta, hfToken string) []DownloadFileSpec {
	assetsDir := getWritablePhononTTSAssetsDir(meta.Lang)
	voicesDir := getWritablePhononVoicesDir()
	baseURL := meta.RepoURL + "/resolve/" + meta.Revision
	specs := make([]DownloadFileSpec, 0, len(phononCheckpointFiles())+len(meta.Voices)+1)
	for _, rel := range phononCheckpointFiles() {
		specs = append(specs, DownloadFileSpec{
			URL:         baseURL + "/" + rel,
			DestPath:    filepath.Join(assetsDir, filepath.FromSlash(rel)),
			Label:       meta.ModelID + "/" + rel,
			BearerToken: hfToken,
		})
	}
	voicesBase := phononVoicesRepoURL + "/resolve/" + phononVoicesRepoRevision
	specs = append(specs, DownloadFileSpec{
		URL:      voicesBase + "/voices.jsonl",
		DestPath: filepath.Join(voicesDir, "voices.jsonl"),
		Label:    "phonon-voices/voices.jsonl",
	})
	for _, v := range meta.Voices {
		specs = append(specs, DownloadFileSpec{
			URL:      voicesBase + "/" + v.Filename,
			DestPath: filepath.Join(voicesDir, filepath.FromSlash(v.Filename)),
			Label:    "phonon-voices/" + v.Name,
		})
	}
	return specs
}

func installPhononTTSDependencies() error {
	uv, err := exec.LookPath("uv")
	if err != nil {
		home, _ := os.UserHomeDir()
		uvName := "uv"
		if runtime.GOOS == "windows" {
			uvName = "uv.exe"
		}
		uv = filepath.Join(home, ".local", "bin", uvName)
		if !fileExists(uv) {
			return fmt.Errorf("Phonon server CPU runtime requires uv; install uv then download the model again")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if err := os.MkdirAll(phononTTSRuntimeDir(), 0755); err != nil {
		return fmt.Errorf("create Phonon runtime directory: %w", err)
	}

	if !fileExists(phononTTSPythonPath()) {
		cmd := exec.CommandContext(ctx, uv, "venv", "--python", "3.12", filepath.Join(phononTTSRuntimeDir(), "venv"))
		var output limitedWorkerLog
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Phonon venv creation failed: %w: %s", err, output.String())
		}
	}

	cmd := exec.CommandContext(ctx, uv, "pip", "install", "--python", phononTTSPythonPath(), "ptts==0.8.5", "numpy>=1.24")
	var output limitedWorkerLog
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Phonon ptts installation failed: %w: %s", err, output.String())
	}

	return os.WriteFile(filepath.Join(phononTTSRuntimeDir(), "installed"), []byte(phononRuntimeVer), 0644)
}

func cleanupOrphanedPhononRuntime() {
	if !isAnyPhononModelInstalled() {
		_ = os.RemoveAll(phononTTSRuntimeDir())
		_ = os.RemoveAll(getWritablePhononVoicesDir())
	}
}

type phononTTSWorker struct {
	cmd        *exec.Cmd
	input      io.WriteCloser
	output     *bufio.Reader
	log        limitedWorkerLog
	sampleRate int
}

type phononTTSWorkerReply struct {
	Ready      bool    `json:"ready"`
	Backend    string  `json:"backend,omitempty"`
	SampleRate int     `json:"sampleRate,omitempty"`
	PCMBase64  string  `json:"pcmBase64,omitempty"`
	Samples    int     `json:"samples,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
	Error      string  `json:"error,omitempty"`
}

var (
	phononTTSLock         sync.Mutex
	activePhononTTSWorker *phononTTSWorker
)

func (w *phononTTSWorker) read(ctx context.Context, timeout time.Duration) (phononTTSWorkerReply, error) {
	type response struct {
		reply phononTTSWorkerReply
		err   error
	}
	ch := make(chan response, 1)
	go func() {
		line, err := w.output.ReadBytes('\n')
		var reply phononTTSWorkerReply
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
			return result.reply, fmt.Errorf("Phonon TTS worker: %w: %s", result.err, w.log.String())
		}
		if result.reply.Error != "" {
			return result.reply, fmt.Errorf("Phonon TTS: %s", result.reply.Error)
		}
		return result.reply, nil
	case <-ctx.Done():
		return phononTTSWorkerReply{}, ctx.Err()
	case <-timer.C:
		return phononTTSWorkerReply{}, fmt.Errorf("Phonon TTS inference timed out")
	}
}

func (w *phononTTSWorker) close() {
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

func closePhononTTSRuntime() {
	phononTTSLock.Lock()
	defer phononTTSLock.Unlock()
	if activePhononTTSWorker != nil {
		activePhononTTSWorker.close()
		activePhononTTSWorker = nil
	}
}

func startPhononTTSWorker(ctx context.Context, python, voicesDir, runtimeDir string, threads int) (*phononTTSWorker, error) {
	workerPath := filepath.Join(runtimeDir, "phonon_tts_worker.py")
	if err := bundledata.MaterializePhononTTSWorker(workerPath); err != nil {
		return nil, err
	}

	args := []string{"-u", workerPath, "--voices-dir", voicesDir, "--threads", fmt.Sprintf("%d", normalizeTTSThreads(threads))}
	worker := &phononTTSWorker{}
	worker.cmd = exec.Command(python, args...)
	worker.cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TOKENIZERS_PARALLELISM=false")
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

	reply, err := worker.read(ctx, 60*time.Second)
	if err != nil || !reply.Ready {
		worker.close()
		return nil, fmt.Errorf("Phonon TTS startup failed: %v", err)
	}
	worker.sampleRate = reply.SampleRate
	if worker.sampleRate <= 0 {
		worker.sampleRate = 24000
	}
	return worker, nil
}

func runPhononTTSInference(ctx context.Context, text, lang, voice string, speed float32, threads int) ([]float32, int, error) {
	releaseMemory := phononTTSModelMemory.use()
	defer releaseMemory()

	phononTTSLock.Lock()
	defer phononTTSLock.Unlock()

	normLang := normalizePhononLang(lang)
	if !hasRequiredPhononModelFiles(normLang) {
		return nil, 0, fmt.Errorf("Phonon 40M (%s) model is not installed", strings.ToUpper(normLang))
	}
	if !isPhononRuntimeInstalled() {
		return nil, 0, fmt.Errorf("Phonon server CPU runtime (ptts) is not installed")
	}

	if activePhononTTSWorker == nil {
		worker, err := startPhononTTSWorker(ctx, phononTTSPythonPath(), getWritablePhononVoicesDir(), phononTTSRuntimeDir(), threads)
		if err != nil {
			return nil, 0, err
		}
		activePhononTTSWorker = worker
	}

	payload := map[string]any{
		"text":     strings.TrimSpace(text),
		"lang":     normLang,
		"modelDir": getWritablePhononTTSAssetsDir(normLang),
		"voice":    normalizePhononVoice(voice),
		"speed":    normalizeTTSSpeed(speed),
	}
	line, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	line = append(line, '\n')

	if _, err := activePhononTTSWorker.input.Write(line); err != nil {
		activePhononTTSWorker.close()
		activePhononTTSWorker = nil
		return nil, 0, fmt.Errorf("Phonon TTS write failed: %w", err)
	}

	reply, err := activePhononTTSWorker.read(ctx, 120*time.Second)
	if err != nil {
		activePhononTTSWorker.close()
		activePhononTTSWorker = nil
		return nil, 0, err
	}

	samples, err := decodeFloat32PCMBase64(reply.PCMBase64)
	if err != nil {
		return nil, 0, err
	}
	sampleRate := reply.SampleRate
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	return samples, sampleRate, nil
}

// handlePhononTTSStatus reports installed Phonon 40M language packs and preset voices for browser WebGPU/WASM playback.
func handlePhononTTSStatus() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		langs := map[string]any{}
		for _, key := range []string{phononModelKeyKo, phononModelKeyEn, phononModelKeyJa} {
			meta := phononModelCatalog[key]
			langs[meta.Lang] = map[string]any{
				"installed": hasRequiredPhononModelFiles(meta.Lang),
				"modelBase": fmt.Sprintf("/__tts-model/phonon/%s/", meta.Lang),
				"voices":    meta.Voices,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"languages":  langs,
			"voicesBase": "/__tts-model/phonon/voices/",
		})
	}
}

// handlePhononTTSAsset serves local Phonon 40M checkpoints and voice embeddings to browser WebGPU/WASM workers.
func handlePhononTTSAsset() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/__tts-model/phonon/")
		rel = strings.TrimPrefix(rel, "/api/tts/phonon/assets/")
		rel = strings.TrimLeft(rel, "/")
		if rel == "" || strings.Contains(rel, "..") {
			http.NotFound(w, r)
			return
		}

		var rootDir string
		var subPath string
		switch {
		case strings.HasPrefix(rel, "voices/"):
			rootDir = getWritablePhononVoicesDir()
			subPath = rel
		case strings.HasPrefix(rel, "ko/"):
			rootDir = getWritablePhononTTSAssetsDir("ko")
			subPath = strings.TrimPrefix(rel, "ko/")
		case strings.HasPrefix(rel, "en/"):
			rootDir = getWritablePhononTTSAssetsDir("en")
			subPath = strings.TrimPrefix(rel, "en/")
		case strings.HasPrefix(rel, "ja/"):
			rootDir = getWritablePhononTTSAssetsDir("ja")
			subPath = strings.TrimPrefix(rel, "ja/")
		default:
			http.NotFound(w, r)
			return
		}

		cleanPath := filepath.Clean(filepath.Join(rootDir, filepath.FromSlash(subPath)))
		absRoot, _ := filepath.Abs(rootDir)
		absTarget, _ := filepath.Abs(cleanPath)
		if !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) && absTarget != absRoot {
			http.NotFound(w, r)
			return
		}
		if !fileExists(absTarget) {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		http.ServeFile(w, r, absTarget)
	}
}
