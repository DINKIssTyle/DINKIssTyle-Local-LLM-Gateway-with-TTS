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
	kwsModelArchiveURL = "https://github.com/k2-fsa/sherpa-onnx/releases/download/kws-models/sherpa-onnx-kws-zipformer-gigaspeech-3.3M-2024-01-01.tar.bz2"
	kwsModelHomepage   = "https://github.com/k2-fsa/sherpa-onnx/releases/tag/kws-models"
	kwsRuntimeVersion  = "sherpa-onnx-1.12"
)

func kwsRuntimeDir() string { return joinAppDataPath(assetsDirName, runtimeDirName, "kws") }

func kwsPythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(kwsRuntimeDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(kwsRuntimeDir(), "venv", "bin", "python")
}

func kwsRequiredFiles() []string {
	return []string{
		"encoder-epoch-12-avg-2-chunk-16-left-64.int8.onnx",
		"decoder-epoch-12-avg-2-chunk-16-left-64.onnx",
		"joiner-epoch-12-avg-2-chunk-16-left-64.int8.onnx",
		"tokens.txt",
		"bpe.model",
	}
}

func isKWSModelInstalled() bool {
	dir := getWritableSTTAssetsDir(kwsModelID)
	for _, name := range kwsRequiredFiles() {
		if !fileExists(filepath.Join(dir, name)) {
			return false
		}
	}
	return true
}

func getKWSModelStatus() ManagedModelStatus {
	installDir := getWritableSTTAssetsDir(kwsModelID)
	installed := isKWSModelInstalled()
	runtimeReady := fileExists(kwsPythonPath()) && fileExists(filepath.Join(kwsRuntimeDir(), "installed"))

	status := "missing"
	message := "Wake-word (KWS) model files are not installed yet."
	active := false
	if installed && runtimeReady {
		status = "ready"
		message = "English wake-word KWS model is installed and ready."
		active = true
	} else if installed {
		status = "runtime-missing"
		message = "KWS runtime is missing. Download this model again to install runtime dependencies."
	}

	return ManagedModelStatus{
		Key:         "stt:" + kwsModelID,
		Kind:        "stt",
		DisplayName: "Sherpa-ONNX KWS (English Wake Word)",
		Provider:    "onnx",
		ModelID:     kwsModelID,
		Installed:   installed,
		Active:      active,
		Status:      status,
		Message:     message,
		InstallDir:  installDir,
		DownloadURL: kwsModelHomepage,
		CanDownload: true,
	}
}

func extractKWSArchive(archivePath, destDir string) error {
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return err
	}
	wanted := make(map[string]bool, len(kwsRequiredFiles()))
	for _, name := range kwsRequiredFiles() {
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
	steps = append(steps, []string{"pip", "install", "--python", kwsPythonPath(), "sherpa-onnx>=1.10,<2", "sentencepiece>=0.2,<1", "numpy>=1.26,<3"})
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
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Reader
	log    limitedWorkerLog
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

func startKWSWorker(python, model, root string) (*kwsWorkerProcess, error) {
	path := filepath.Join(root, "kws_worker.py")
	if err := bundledata.MaterializeKWSWorker(path); err != nil {
		return nil, err
	}
	cmd := exec.Command(python, "-u", path, "--model", model)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	worker := &kwsWorkerProcess{cmd: cmd, input: stdin, output: bufio.NewReader(stdout)}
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
	Open(sessionID string, keywords []string, score, threshold float64) ([]string, error)
	PushAudio(sessionID string, pcm []byte) (bool, string, error)
	Reset(sessionID string) error
	CloseSession(sessionID string) error
}

var (
	kwsLock           sync.Mutex
	activeKWSWorker   *kwsWorkerProcess
	kwsBackendOverride kwsBackend
)

func closeKWSRuntime() {
	kwsLock.Lock()
	defer kwsLock.Unlock()
	if activeKWSWorker != nil {
		activeKWSWorker.close()
		activeKWSWorker = nil
	}
}

func sendKWSWorkerRequestLocked(req kwsWorkerRequest, timeout time.Duration) (kwsWorkerReply, error) {
	if status := getKWSModelStatus(); !status.Active {
		return kwsWorkerReply{}, fmt.Errorf("KWS: %s", status.Message)
	}
	if activeKWSWorker == nil {
		worker, err := startKWSWorker(kwsPythonPath(), getWritableSTTAssetsDir(kwsModelID), kwsRuntimeDir())
		if err != nil {
			return kwsWorkerReply{}, err
		}
		activeKWSWorker = worker
	}
	if err := json.NewEncoder(activeKWSWorker.input).Encode(req); err != nil {
		activeKWSWorker.close()
		activeKWSWorker = nil
		return kwsWorkerReply{}, err
	}
	reply, err := activeKWSWorker.read(timeout)
	if err != nil && !strings.HasPrefix(err.Error(), "KWS: ") {
		activeKWSWorker.close()
		activeKWSWorker = nil
	}
	return reply, err
}

type localKWSBackend struct{}

func (localKWSBackend) Open(sessionID string, keywords []string, score, threshold float64) ([]string, error) {
	release := kwsModelMemory.use()
	defer release()
	kwsLock.Lock()
	defer kwsLock.Unlock()
	reply, err := sendKWSWorkerRequestLocked(kwsWorkerRequest{
		Op: "open", SessionID: sessionID, Keywords: keywords, Score: score, Threshold: threshold,
	}, 15*time.Second)
	if err != nil {
		return nil, err
	}
	return reply.Keywords, nil
}

func (localKWSBackend) PushAudio(sessionID string, pcm []byte) (bool, string, error) {
	release := kwsModelMemory.use()
	defer release()
	kwsLock.Lock()
	defer kwsLock.Unlock()
	reply, err := sendKWSWorkerRequestLocked(kwsWorkerRequest{
		Op: "audio", SessionID: sessionID, Audio: base64.StdEncoding.EncodeToString(pcm),
	}, 10*time.Second)
	if err != nil {
		return false, "", err
	}
	return reply.Detected, reply.Keyword, nil
}

func (localKWSBackend) Reset(sessionID string) error {
	release := kwsModelMemory.use()
	defer release()
	kwsLock.Lock()
	defer kwsLock.Unlock()
	if activeKWSWorker == nil {
		return nil
	}
	_, err := sendKWSWorkerRequestLocked(kwsWorkerRequest{Op: "reset", SessionID: sessionID}, 5*time.Second)
	return err
}

func (localKWSBackend) CloseSession(sessionID string) error {
	kwsLock.Lock()
	defer kwsLock.Unlock()
	if activeKWSWorker == nil {
		return nil
	}
	_, err := sendKWSWorkerRequestLocked(kwsWorkerRequest{Op: "close", SessionID: sessionID}, 5*time.Second)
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
