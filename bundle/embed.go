// Package bundledata exposes small runtime resources that must remain
// available even when a platform packager omits external bundle files.
package bundledata

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed skills/builtin
var builtinSkills embed.FS

//go:embed runtimes/jev_worker.py
var jevWorker []byte

//go:embed runtimes/whisper_worker.py
var whisperWorker []byte

//go:embed runtimes/qwen_asr_worker.py
var qwenSTTWorker []byte

//go:embed runtimes/cohere_asr_worker.py
var cohereSTTWorker []byte

//go:embed runtimes/kws_worker.py
var kwsWorker []byte

//go:embed runtimes/libra_tts_worker.py
var libraTTSWorker []byte

//go:embed runtimes/supertonic_mlx_worker.py
var supertonicMLXWorker []byte

//go:embed runtimes/phonon_tts_worker.py
var phononTTSWorker []byte

func MaterializeQwenSTTWorker(path string) error {
	if err := MaterializeWhisperWorker(filepath.Join(filepath.Dir(path), "whisper_worker.py")); err != nil {
		return err
	}
	return os.WriteFile(path, qwenSTTWorker, 0644)
}

func MaterializeCohereSTTWorker(path string) error {
	if err := MaterializeWhisperWorker(filepath.Join(filepath.Dir(path), "whisper_worker.py")); err != nil {
		return err
	}
	return os.WriteFile(path, cohereSTTWorker, 0644)
}

func MaterializeKWSWorker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, kwsWorker, 0644)
}

func MaterializeLibraTTSWorker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, libraTTSWorker, 0644)
}

func MaterializeSupertonicMLXWorker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, supertonicMLXWorker, 0644)
}

func MaterializePhononTTSWorker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, phononTTSWorker, 0644)
}

//go:embed runtimes/Silero-VAD-LICENSE.txt
var sileroLicense []byte

func MaterializeWhisperWorker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "Silero-VAD-LICENSE.txt"), sileroLicense, 0644); err != nil {
		return err
	}
	return os.WriteFile(path, whisperWorker, 0644)
}

func MaterializeJevWorker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, jevWorker, 0644)
}

// MaterializeBuiltinSkills writes the embedded, app-managed built-in skills to
// target. User skills live in a separate directory and are never touched.
func MaterializeBuiltinSkills(target string) error {
	root, err := fs.Sub(builtinSkills, "skills/builtin")
	if err != nil {
		return err
	}
	return fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		destination := filepath.Join(target, filepath.FromSlash(path))
		if entry.IsDir() {
			return os.MkdirAll(destination, 0755)
		}
		data, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0644)
	})
}
