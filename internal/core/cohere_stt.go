package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	cohereSTTModelIDNano       = "cohere-transcribe-2.0-nano"
	cohereSTTModelIDFull       = "cohere-transcribe-2.0"
	cohereSTTModelURLNano      = "https://huggingface.co/CohereLabs/cohere-transcribe-2.0-nano"
	cohereSTTModelURLFull      = "https://huggingface.co/CohereLabs/cohere-transcribe-2.0"
	cohereSTTModelRevisionNano = "5c711e69110b7a9759876fe2e1ad4d831ab7bdc8"
	cohereSTTModelRevisionFull = "48365bd792a8542f8a833ee468c261106a9dc80d"
	cohereSTTRuntimeVersion    = "transformers-5.27.0"
)

func isCohereSTTModelID(modelID string) bool {
	return modelID == cohereSTTModelIDNano || modelID == cohereSTTModelIDFull
}

func cohereSTTRuntimeDir() string {
	return joinAppDataPath(assetsDirName, runtimeDirName, "cohere-transcribe")
}

func cohereSTTPythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(cohereSTTRuntimeDir(), "venv", "Scripts", "python.exe")
	}
	return filepath.Join(cohereSTTRuntimeDir(), "venv", "bin", "python")
}

func cohereSTTFiles() []string {
	return []string{
		"config.json",
		"generation_config.json",
		"model.safetensors",
		"processor_config.json",
		"chat_template.jinja",
		"tokenizer.json",
		"tokenizer_config.json",
		"special_tokens_map.json",
		"alignment_tokenizer/tokenizer.json",
		"alignment_tokenizer/tokenizer_config.json",
		"silero_vad.onnx",
	}
}

func cohereSTTModelMeta(modelID string) (displayName, modelURL, revision string, ok bool) {
	switch modelID {
	case cohereSTTModelIDNano:
		return "Cohere Transcribe 2.0 Nano (450M / PyTorch)", cohereSTTModelURLNano, cohereSTTModelRevisionNano, true
	case cohereSTTModelIDFull:
		return "Cohere Transcribe 2.0 (2B / PyTorch)", cohereSTTModelURLFull, cohereSTTModelRevisionFull, true
	default:
		return "", "", "", false
	}
}

func normalizeCohereTranscriptMode(mode string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(mode))
	if trimmed == "" {
		return "clean", nil
	}
	if trimmed != "clean" && trimmed != "verbatim" {
		return "", fmt.Errorf("invalid transcriptMode: %s", mode)
	}
	return trimmed, nil
}

// Cohere Transcribe 2.0 requires Transformers 5.27+; isolate from Whisper (4.57.6) and Qwen3-ASR.
func installCohereSTTDependencies() error {
	uv, err := exec.LookPath("uv")
	if err != nil {
		home, _ := os.UserHomeDir()
		uvName := "uv"
		if runtime.GOOS == "windows" {
			uvName = "uv.exe"
		}
		uv = filepath.Join(home, ".local", "bin", uvName)
		if !fileExists(uv) {
			return fmt.Errorf("Cohere Transcribe setup requires uv; install uv then download the model again")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	steps := [][]string{}
	if !fileExists(cohereSTTPythonPath()) {
		steps = append(steps, []string{"venv", "--python", "3.12", filepath.Join(cohereSTTRuntimeDir(), "venv")})
	}
	steps = append(steps, []string{
		"pip", "install", "--python", cohereSTTPythonPath(),
		"transformers[audio]==5.27.0",
		"torch>=2.4,<3",
		"numpy>=1.26,<3",
		"onnxruntime>=1.20,<2",
	})
	for _, args := range steps {
		cmd := exec.CommandContext(ctx, uv, args...)
		var output limitedWorkerLog
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Cohere Transcribe runtime installation failed: %w: %s", err, output.String())
		}
	}
	return os.WriteFile(filepath.Join(cohereSTTRuntimeDir(), "installed"), []byte(cohereSTTRuntimeVersion), 0644)
}

var cohereSTTLock sync.Mutex
var activeCohereSTTWorker *sttWorker // protected by cohereSTTLock
var activeCohereSTTModelID string    // protected by cohereSTTLock

func closeCohereSTTRuntime() {
	cohereSTTLock.Lock()
	defer cohereSTTLock.Unlock()
	if activeCohereSTTWorker != nil {
		activeCohereSTTWorker.close()
		activeCohereSTTWorker = nil
		activeCohereSTTModelID = ""
	}
}

func startCohereSTTWorker(python, model, root string) (*sttWorker, error) {
	path := filepath.Join(root, "cohere_asr_worker.py")
	if err := bundledata.MaterializeCohereSTTWorker(path); err != nil {
		return nil, err
	}
	return launchSTTWorker(python, "Cohere Transcribe 2.0", []string{"-u", path, "--model", model})
}

func runCohereSTTInference(modelID string, audio []byte, format, lang, speechFilter, transcriptMode string, preview bool) (sttWorkerReply, error) {
	if !isCohereSTTModelID(modelID) {
		return sttWorkerReply{}, fmt.Errorf("unknown Cohere Transcribe model: %s", modelID)
	}
	mode, err := normalizeCohereTranscriptMode(transcriptMode)
	if err != nil {
		return sttWorkerReply{}, err
	}
	releaseMemory := cohereModelMemory.use()
	defer releaseMemory()
	started := time.Now()
	if preview {
		if !cohereSTTLock.TryLock() {
			return sttWorkerReply{}, errSTTBusy
		}
	} else {
		cohereSTTLock.Lock()
	}
	defer cohereSTTLock.Unlock()
	lockMS := float64(time.Since(started).Microseconds()) / 1000
	engineStarted := time.Now()
	if status := getSTTModelStatusFor(modelID); !status.Active {
		return sttWorkerReply{}, fmt.Errorf("Cohere Transcribe 2.0: %s", status.Message)
	}
	if activeCohereSTTWorker != nil && activeCohereSTTModelID != "" && activeCohereSTTModelID != modelID {
		activeCohereSTTWorker.close()
		activeCohereSTTWorker = nil
		activeCohereSTTModelID = ""
	}
	if activeCohereSTTWorker == nil {
		worker, err := startCohereSTTWorker(cohereSTTPythonPath(), getWritableSTTAssetsDir(modelID), cohereSTTRuntimeDir())
		if err != nil {
			return sttWorkerReply{}, err
		}
		activeCohereSTTWorker = worker
		activeCohereSTTModelID = modelID
	}
	request := STTTranscribeRequest{
		Audio:          base64.StdEncoding.EncodeToString(audio),
		Format:         format,
		Language:       lang,
		SpeechFilter:   speechFilter,
		TranscriptMode: mode,
	}
	if err := json.NewEncoder(activeCohereSTTWorker.input).Encode(request); err != nil {
		activeCohereSTTWorker.close()
		activeCohereSTTWorker = nil
		activeCohereSTTModelID = ""
		return sttWorkerReply{}, err
	}
	reply, err := activeCohereSTTWorker.read(90 * time.Second)
	reply.LockMS = lockMS
	reply.EngineMS = float64(time.Since(engineStarted).Microseconds()) / 1000
	if err != nil && reply.Error == "" {
		activeCohereSTTWorker.close()
		activeCohereSTTWorker = nil
		activeCohereSTTModelID = ""
	}
	return reply, err
}
