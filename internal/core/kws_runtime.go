package core

import (
	"archive/tar"
	"bufio"
	"compress/bzip2"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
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
	kwsModelID         = "sherpa-onnx-kws-en"
	kwsModelIDEn       = "sherpa-onnx-kws-en"
	kwsModelIDZhEn     = "sherpa-onnx-kws-zh-en"
	kwsModelIDKo       = "sherpa-onnx-kws-ko"
	kwsModelArchiveURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/kws-models/sherpa-onnx-kws-zipformer-gigaspeech-3.3M-2024-01-01.tar.bz2"
	kwsZhEnArchiveURL  = "https://github.com/k2-fsa/sherpa-onnx/releases/download/kws-models/sherpa-onnx-kws-zipformer-zh-en-3M-2025-12-20.tar.bz2"
	kwsKoModelBaseURL  = "https://huggingface.co/kairess/ko-kws-zipformer-tiny/resolve/main"
	kwsKoModelHomepage = "https://huggingface.co/kairess/ko-kws-zipformer-tiny"
	kwsModelHomepage   = "https://github.com/k2-fsa/sherpa-onnx/releases/tag/kws-models"
	kwsRuntimeVersion  = "sherpa-onnx-1.12-pypinyin"
)

func kwsRuntimeDir() string { return joinAppDataPath(assetsDirName, runtimeDirName, "kws") }

func kwsPythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(kwsRuntimeDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(kwsRuntimeDir(), "venv", "bin", "python")
}

func normalizeKWSModelID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ko", "korean", kwsModelIDKo:
		return kwsModelIDKo
	case "zh-en", "zh", "zh_en", "chinese", kwsModelIDZhEn:
		return kwsModelIDZhEn
	default:
		return kwsModelIDEn
	}
}

func kwsModelLang(modelID string) string {
	switch normalizeKWSModelID(modelID) {
	case kwsModelIDKo:
		return "ko"
	case kwsModelIDZhEn:
		return "zh-en"
	default:
		return "en"
	}
}

func kwsRequiredFiles() []string { return kwsRequiredFilesFor(kwsModelIDEn) }

func kwsRequiredFilesFor(modelID string) []string {
	switch normalizeKWSModelID(modelID) {
	case kwsModelIDKo:
		return []string{
			"encoder.int8.onnx",
			"decoder.int8.onnx",
			"joiner.int8.onnx",
			"tokens.txt",
			"bpe.model",
		}
	case kwsModelIDZhEn:
		return []string{
			"encoder-epoch-13-avg-2-chunk-16-left-64.int8.onnx",
			"decoder-epoch-13-avg-2-chunk-16-left-64.onnx",
			"joiner-epoch-13-avg-2-chunk-16-left-64.int8.onnx",
			"tokens.txt",
			"en.phone",
		}
	default:
		return []string{
			"encoder-epoch-12-avg-2-chunk-16-left-64.int8.onnx",
			"decoder-epoch-12-avg-2-chunk-16-left-64.onnx",
			"joiner-epoch-12-avg-2-chunk-16-left-64.int8.onnx",
			"tokens.txt",
			"bpe.model",
		}
	}
}

func isKWSModelInstalledFor(modelID string) bool {
	modelID = normalizeKWSModelID(modelID)
	dir := getWritableSTTAssetsDir(modelID)
	for _, name := range kwsRequiredFilesFor(modelID) {
		if !fileExists(filepath.Join(dir, name)) {
			return false
		}
	}
	return true
}

func getKWSModelStatus() ManagedModelStatus { return getKWSModelStatusFor(kwsModelIDEn) }

func getKWSModelStatusFor(modelID string) ManagedModelStatus {
	modelID = normalizeKWSModelID(modelID)
	displayName := "Sherpa-ONNX KWS (English Wake Word)"
	downloadURL := kwsModelHomepage
	readyMsg := "English wake-word KWS model is installed and ready."
	switch modelID {
	case kwsModelIDKo:
		displayName = "Sherpa-ONNX KWS (Korean Wake Word)"
		downloadURL = kwsKoModelHomepage
		readyMsg = "Korean wake-word KWS model is installed and ready."
	case kwsModelIDZhEn:
		displayName = "Sherpa-ONNX KWS (Chinese & English Wake Word)"
		downloadURL = kwsModelHomepage
		readyMsg = "Chinese & English wake-word KWS model is installed and ready."
	}

	installDir := getWritableSTTAssetsDir(modelID)
	installed := isKWSModelInstalledFor(modelID)
	runtimeReady := fileExists(kwsPythonPath()) && fileExists(filepath.Join(kwsRuntimeDir(), "installed"))

	status := "missing"
	message := "Wake-word (KWS) model files are not installed yet."
	active := false
	if installed && runtimeReady {
		status = "ready"
		message = readyMsg
		active = true
	} else if installed {
		status = "runtime-missing"
		message = "KWS runtime is missing. Download this model again to install runtime dependencies."
	}

	return ManagedModelStatus{
		Key:         "stt:" + modelID,
		Kind:        "stt",
		DisplayName: displayName,
		Provider:    "onnx",
		ModelID:     modelID,
		Installed:   installed,
		Active:      active,
		Status:      status,
		Message:     message,
		InstallDir:  installDir,
		DownloadURL: downloadURL,
		CanDownload: true,
	}
}

func extractKWSArchive(archivePath, destDir string) error {
	return extractKWSArchiveFor(archivePath, destDir, kwsRequiredFilesFor(kwsModelIDEn))
}

func extractKWSArchiveFor(archivePath, destDir string, required []string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	wanted := make(map[string]bool, len(required))
	for _, name := range required {
		wanted[name] = true
	}

	file, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open KWS archive: %w", err)
	}
	defer file.Close()

	tr := tar.NewReader(bzip2.NewReader(file))
	extracted := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read KWS archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if !wanted[base] {
			continue
		}
		target := filepath.Join(destDir, base)
		tmp := target + ".tmp"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
		if err != nil {
			return fmt.Errorf("create KWS file %s: %w", base, err)
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 64<<20)); err != nil {
			_ = out.Close()
			_ = os.Remove(tmp)
			return fmt.Errorf("extract KWS file %s: %w", base, err)
		}
		if err := out.Close(); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		extracted++
	}
	if extracted < len(wanted) {
		return fmt.Errorf("KWS archive missing required files (extracted %d/%d)", extracted, len(wanted))
	}
	_ = os.Remove(archivePath)
	return nil
}

func installKWSDependencies() error {
	uv, err := exec.LookPath("uv")
	if err != nil {
		home, _ := os.UserHomeDir()
		uv = filepath.Join(home, ".local", "bin", "uv")
		if !fileExists(uv) {
			return fmt.Errorf("KWS runtime setup requires uv; install uv, then download the model again")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	steps := [][]string{}
	if !fileExists(kwsPythonPath()) {
		steps = append(steps, []string{"venv", "--python", "3.12", filepath.Join(kwsRuntimeDir(), "venv")})
	}
	steps = append(steps, []string{"pip", "install", "--python", kwsPythonPath(), "sherpa-onnx>=1.10,<2", "sentencepiece>=0.2,<1", "numpy>=1.26,<3", "pypinyin>=0.51,<1"})
	for _, args := range steps {
		cmd := exec.CommandContext(ctx, uv, args...)
		var output limitedWorkerLog
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("KWS runtime installation failed: %w: %s", err, output.String())
		}
	}
	return os.WriteFile(filepath.Join(kwsRuntimeDir(), "installed"), []byte(kwsRuntimeVersion), 0644)
}

type kwsWorkerRequest struct {
	Op        string   `json:"op"`
	SessionID string   `json:"sessionId,omitempty"`
	Keywords  []string `json:"keywords,omitempty"`
	Score     float64  `json:"score,omitempty"`
	Threshold float64  `json:"threshold,omitempty"`
	Audio     string   `json:"audio,omitempty"`
}

type kwsWorkerReply struct {
	Ready    bool     `json:"ready,omitempty"`
	OK       bool     `json:"ok,omitempty"`
	Detected bool     `json:"detected,omitempty"`
	Keyword  string   `json:"keyword,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	Error    string   `json:"error,omitempty"`
}

type kwsWorkerProcess struct {
	modelID string
	cmd     *exec.Cmd
	input   io.WriteCloser
	output  *bufio.Reader
	log     limitedWorkerLog
}

func (w *kwsWorkerProcess) read(timeout time.Duration) (kwsWorkerReply, error) {
	type result struct {
		reply kwsWorkerReply
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := w.output.ReadBytes('\n')
		var reply kwsWorkerReply
		if err == nil {
			err = json.Unmarshal(line, &reply)
		}
		ch <- result{reply, err}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			return res.reply, fmt.Errorf("KWS worker: %w: %s", res.err, w.log.String())
		}
		if res.reply.Error != "" {
			return res.reply, fmt.Errorf("KWS: %s", res.reply.Error)
		}
		return res.reply, nil
	case <-time.After(timeout):
		return kwsWorkerReply{}, fmt.Errorf("KWS worker timed out")
	}
}

func (w *kwsWorkerProcess) close() {
	if w == nil {
		return
	}
	_ = w.input.Close()
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_ = w.cmd.Wait()
	}
}

func startKWSWorker(python, modelDir, modelID, root string) (*kwsWorkerProcess, error) {
	path := filepath.Join(root, "kws_worker.py")
	if err := bundledata.MaterializeKWSWorker(path); err != nil {
		return nil, err
	}
	cmd := exec.Command(python, "-u", path, "--model", modelDir, "--lang", kwsModelLang(modelID))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	worker := &kwsWorkerProcess{modelID: modelID, cmd: cmd, input: stdin, output: bufio.NewReader(stdout)}
	cmd.Stderr = &worker.log
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	reply, err := worker.read(30 * time.Second)
	if err != nil || !reply.Ready {
		worker.close()
		if err == nil {
			err = fmt.Errorf("KWS worker failed to report ready")
		}
		return nil, err
	}
	return worker, nil
}

// kwsBackend abstracts the KWS worker so unit tests can inject a mock backend.
type kwsBackend interface {
	Open(modelID, sessionID string, keywords []string, score, threshold float64) ([]string, error)
	PushAudio(modelID, sessionID string, pcm []byte) (bool, string, error)
	Reset(modelID, sessionID string) error
	CloseSession(modelID, sessionID string) error
}

var (
	kwsLock            sync.Mutex
	activeKWSWorkers   = map[string]*kwsWorkerProcess{}
	kwsBackendOverride kwsBackend
)

func closeKWSRuntime() {
	kwsLock.Lock()
	defer kwsLock.Unlock()
	for id, worker := range activeKWSWorkers {
		worker.close()
		delete(activeKWSWorkers, id)
	}
}

func sendKWSWorkerRequestLocked(modelID string, req kwsWorkerRequest, timeout time.Duration) (kwsWorkerReply, error) {
	modelID = normalizeKWSModelID(modelID)
	if status := getKWSModelStatusFor(modelID); !status.Active {
		return kwsWorkerReply{}, fmt.Errorf("KWS (%s): %s", kwsModelLang(modelID), status.Message)
	}
	worker := activeKWSWorkers[modelID]
	if worker == nil {
		var err error
		worker, err = startKWSWorker(kwsPythonPath(), getWritableSTTAssetsDir(modelID), modelID, kwsRuntimeDir())
		if err != nil {
			return kwsWorkerReply{}, err
		}
		activeKWSWorkers[modelID] = worker
	}
	if err := json.NewEncoder(worker.input).Encode(req); err != nil {
		worker.close()
		delete(activeKWSWorkers, modelID)
		return kwsWorkerReply{}, err
	}
	reply, err := worker.read(timeout)
	if err != nil && !strings.HasPrefix(err.Error(), "KWS: ") {
		worker.close()
		delete(activeKWSWorkers, modelID)
	}
	return reply, err
}

type localKWSBackend struct{}

func (localKWSBackend) Open(modelID, sessionID string, keywords []string, score, threshold float64) ([]string, error) {
	release := kwsModelMemory.use()
	defer release()
	kwsLock.Lock()
	defer kwsLock.Unlock()
	reply, err := sendKWSWorkerRequestLocked(modelID, kwsWorkerRequest{
		Op: "open", SessionID: sessionID, Keywords: keywords, Score: score, Threshold: threshold,
	}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	return reply.Keywords, nil
}

func (localKWSBackend) PushAudio(modelID, sessionID string, pcm []byte) (bool, string, error) {
	release := kwsModelMemory.use()
	defer release()
	kwsLock.Lock()
	defer kwsLock.Unlock()
	reply, err := sendKWSWorkerRequestLocked(modelID, kwsWorkerRequest{
		Op: "audio", SessionID: sessionID, Audio: base64.StdEncoding.EncodeToString(pcm),
	}, 10*time.Second)
	if err != nil {
		return false, "", err
	}
	return reply.Detected, reply.Keyword, nil
}

func (localKWSBackend) Reset(modelID, sessionID string) error {
	release := kwsModelMemory.use()
	defer release()
	kwsLock.Lock()
	defer kwsLock.Unlock()
	modelID = normalizeKWSModelID(modelID)
	if activeKWSWorkers[modelID] == nil {
		return nil
	}
	_, err := sendKWSWorkerRequestLocked(modelID, kwsWorkerRequest{Op: "reset", SessionID: sessionID}, 5*time.Second)
	return err
}

func (localKWSBackend) CloseSession(modelID, sessionID string) error {
	kwsLock.Lock()
	defer kwsLock.Unlock()
	modelID = normalizeKWSModelID(modelID)
	if activeKWSWorkers[modelID] == nil {
		return nil
	}
	_, err := sendKWSWorkerRequestLocked(modelID, kwsWorkerRequest{Op: "close", SessionID: sessionID}, 5*time.Second)
	return err
}

func currentKWSBackend() kwsBackend {
	kwsLock.Lock()
	override := kwsBackendOverride
	kwsLock.Unlock()
	if override != nil {
		return override
	}
	return localKWSBackend{}
}
