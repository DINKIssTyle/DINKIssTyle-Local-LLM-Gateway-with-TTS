package core

import (
	"archive/zip"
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

	"dinkisstyle-chat/internal/mcp"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const chromeForTestingManifestURL = "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json"

type BrowserAssetStatus struct {
	Supported      bool   `json:"supported"`
	Installed      bool   `json:"installed"`
	Downloading    bool   `json:"downloading"`
	Installing     bool   `json:"installing"`
	Version        string `json:"version"`
	ExecutablePath string `json:"executablePath"`
	InstallDir     string `json:"installDir"`
	Message        string `json:"message"`
	DiskBytes      int64  `json:"diskBytes,omitempty"`
	EstimatedBytes int64  `json:"estimatedBytes,omitempty"`
	RuntimeState   string `json:"runtimeState,omitempty"`
	CanUninstall   bool   `json:"canUninstall"`
}

type chromeForTestingMetadata struct {
	Version     string `json:"version"`
	DownloadURL string `json:"downloadUrl"`
	Platform    string `json:"platform"`
	InstalledAt string `json:"installedAt"`
}

var browserAssetState struct {
	sync.Mutex
	downloading bool
	installing  bool
}

func chromeForTestingExecutableName() string {
	if runtime.GOOS == "windows" {
		return "chrome-headless-shell.exe"
	}
	return "chrome-headless-shell"
}

func chromeForTestingExecutablePath() string {
	return filepath.Join(getChromeForTestingInstallDir(), chromeForTestingExecutableName())
}

func isUsableChromeExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0111 != 0
}

func findChromeForTestingExecutable() string {
	path := chromeForTestingExecutablePath()
	if !isUsableChromeExecutable(path) {
		return ""
	}
	return path
}

func chromeForTestingPlatform() (string, error) {
	switch runtime.GOOS {
	case "darwin":
		switch runtime.GOARCH {
		case "arm64":
			return "mac-arm64", nil
		case "amd64":
			return "mac-x64", nil
		default:
			return "", fmt.Errorf("unsupported macOS architecture: %s", runtime.GOARCH)
		}
	case "windows":
		switch runtime.GOARCH {
		case "amd64", "arm64":
			return "win64", nil
		case "386":
			return "win32", nil
		default:
			return "", fmt.Errorf("unsupported Windows architecture: %s", runtime.GOARCH)
		}
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return "linux64", nil
		default:
			return "", fmt.Errorf("unsupported Linux architecture: %s (Chrome for Testing provides linux64)", runtime.GOARCH)
		}
	default:
		return "", fmt.Errorf("unsupported operating system for Chrome for Testing: %s", runtime.GOOS)
	}
}

func readChromeForTestingMetadata() chromeForTestingMetadata {
	var metadata chromeForTestingMetadata
	data, err := os.ReadFile(filepath.Join(getChromeForTestingInstallDir(), "metadata.json"))
	if err == nil {
		_ = json.Unmarshal(data, &metadata)
	}
	return metadata
}

func (a *App) GetBrowserAssetStatus() BrowserAssetStatus {
	_, platformErr := chromeForTestingPlatform()
	executable := findChromeForTestingExecutable()
	metadata := readChromeForTestingMetadata()

	browserAssetState.Lock()
	downloading := browserAssetState.downloading
	installing := browserAssetState.installing
	browserAssetState.Unlock()

	installDir := getChromeForTestingInstallDir()
	diskBytes := dirDiskUsageBytes(installDir)

	status := BrowserAssetStatus{
		Supported:      platformErr == nil,
		Installed:      executable != "",
		Downloading:    downloading,
		Installing:     installing,
		Version:        metadata.Version,
		ExecutablePath: executable,
		InstallDir:     installDir,
		DiskBytes:      diskBytes,
		EstimatedBytes: 300 << 20,
		CanUninstall:   (executable != "" || diskBytes > 0) && !downloading && !installing,
		Message:        "Dedicated Chromium is not installed.",
	}
	if platformErr != nil {
		status.Message = platformErr.Error()
		status.RuntimeState = "unsupported"
	} else if installing || downloading {
		if installing {
			status.Message = "Installing Chrome for Testing..."
		} else {
			status.Message = "Downloading Chrome for Testing..."
		}
		status.RuntimeState = "downloading"
	} else if status.Installed {
		status.Message = "Dedicated Chromium is ready for app tool web access."
		if chromeModelMemory.inUse() {
			status.RuntimeState = "in-use"
		} else {
			status.RuntimeState = "unloaded"
		}
	} else {
		status.RuntimeState = "not-installed"
	}
	return status
}

func fetchChromeForTestingDownload() (chromeForTestingMetadata, error) {
	platform, err := chromeForTestingPlatform()
	if err != nil {
		return chromeForTestingMetadata{}, err
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(chromeForTestingManifestURL)
	if err != nil {
		return chromeForTestingMetadata{}, fmt.Errorf("fetch Chrome for Testing manifest: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return chromeForTestingMetadata{}, fmt.Errorf("fetch Chrome for Testing manifest: HTTP %d", resp.StatusCode)
	}

	var manifest struct {
		Channels map[string]struct {
			Version   string `json:"version"`
			Downloads struct {
				ChromeHeadlessShell []struct {
					Platform string `json:"platform"`
					URL      string `json:"url"`
				} `json:"chrome-headless-shell"`
			} `json:"downloads"`
		} `json:"channels"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&manifest); err != nil {
		return chromeForTestingMetadata{}, fmt.Errorf("decode Chrome for Testing manifest: %w", err)
	}
	stable, ok := manifest.Channels["Stable"]
	if !ok {
		return chromeForTestingMetadata{}, fmt.Errorf("Chrome for Testing manifest has no Stable channel")
	}
	for _, download := range stable.Downloads.ChromeHeadlessShell {
		if download.Platform == platform && strings.HasPrefix(download.URL, "https://") {
			return chromeForTestingMetadata{
				Version:     stable.Version,
				DownloadURL: download.URL,
				Platform:    platform,
			}, nil
		}
	}
	return chromeForTestingMetadata{}, fmt.Errorf("Chrome for Testing has no download for %s", platform)
}

func downloadChromeArchive(url, destination string) error {
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download Chrome for Testing: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > 0 && resp.ContentLength > 500<<20 {
		return fmt.Errorf("Chrome for Testing archive is unexpectedly large")
	}

	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, io.LimitReader(resp.Body, (500<<20)+1))
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written > 500<<20 {
		return fmt.Errorf("Chrome for Testing archive exceeded the size limit")
	}
	return nil
}

func installChromeForTesting(metadata chromeForTestingMetadata, onDownloaded func()) error {
	installDir := getChromeForTestingInstallDir()
	parentDir := filepath.Dir(installDir)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return err
	}
	workDir, err := os.MkdirTemp(parentDir, ".chrome-for-testing-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	archivePath := filepath.Join(workDir, "chrome.zip")
	if err := downloadChromeArchive(metadata.DownloadURL, archivePath); err != nil {
		return err
	}
	onDownloaded()
	extractDir := filepath.Join(workDir, "extract")
	if err := os.MkdirAll(extractDir, 0755); err != nil {
		return err
	}
	if err := extractChromeArchive(archivePath, extractDir); err != nil {
		return err
	}

	extractedRuntime := filepath.Join(extractDir, "chrome-headless-shell-"+metadata.Platform)
	extractedExecutable := filepath.Join(extractedRuntime, chromeForTestingExecutableName())
	if !isUsableChromeExecutable(extractedExecutable) {
		return fmt.Errorf("downloaded archive does not contain a valid Chrome for Testing executable")
	}

	newInstallDir := filepath.Join(workDir, "install")
	if err := os.MkdirAll(newInstallDir, 0755); err != nil {
		return err
	}
	entries, err := os.ReadDir(extractedRuntime)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.Rename(filepath.Join(extractedRuntime, entry.Name()), filepath.Join(newInstallDir, entry.Name())); err != nil {
			return err
		}
	}
	metadata.InstalledAt = time.Now().UTC().Format(time.RFC3339)
	metadataData, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(newInstallDir, "metadata.json"), metadataData, 0644); err != nil {
		return err
	}

	backupDir := installDir + ".previous"
	_ = os.RemoveAll(backupDir)
	if _, err := os.Stat(installDir); err == nil {
		if err := os.Rename(installDir, backupDir); err != nil {
			return err
		}
	}
	if err := os.Rename(newInstallDir, installDir); err != nil {
		_ = os.Rename(backupDir, installDir)
		return err
	}
	_ = os.RemoveAll(backupDir)
	return nil
}

func extractChromeArchive(archivePath, extractDir string) error {
	if runtime.GOOS == "darwin" {
		if output, err := exec.Command("/usr/bin/ditto", "-x", "-k", archivePath, extractDir).CombinedOutput(); err != nil {
			return fmt.Errorf("extract Chrome for Testing: %w (%s)", err, strings.TrimSpace(string(output)))
		}
		return nil
	}
	return extractChromeZipArchive(archivePath, extractDir)
}

func extractChromeZipArchive(archivePath, extractDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open Chrome for Testing archive: %w", err)
	}
	defer zr.Close()

	cleanRoot := filepath.Clean(extractDir) + string(os.PathSeparator)
	for _, f := range zr.File {
		targetPath := filepath.Clean(filepath.Join(extractDir, f.Name))
		if !strings.HasPrefix(targetPath, cleanRoot) {
			return fmt.Errorf("invalid archive entry path: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return err
		}
		if f.Mode()&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			linkBytes, readErr := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			if readErr != nil {
				return readErr
			}
			if err := os.Symlink(string(linkBytes), targetPath); err != nil {
				return err
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeOutErr := out.Close()
		closeInErr := rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeOutErr != nil {
			return closeOutErr
		}
		if closeInErr != nil {
			return closeInErr
		}
	}
	return nil
}

func (a *App) DownloadBrowserAsset() error {
	browserAssetState.Lock()
	if browserAssetState.downloading {
		browserAssetState.Unlock()
		return fmt.Errorf("Chrome for Testing is already being downloaded")
	}
	browserAssetState.downloading = true
	browserAssetState.Unlock()
	defer func() {
		browserAssetState.Lock()
		browserAssetState.downloading = false
		browserAssetState.installing = false
		browserAssetState.Unlock()
	}()

	notifyProgress := func() {
		if a.ctx != nil {
			wruntime.EventsEmit(a.ctx, "browser-asset-progress")
		}
	}
	notifyProgress()
	metadata, err := fetchChromeForTestingDownload()
	if err != nil {
		return err
	}
	if err := installChromeForTesting(metadata, func() {
		browserAssetState.Lock()
		browserAssetState.installing = true
		browserAssetState.Unlock()
		notifyProgress()
	}); err != nil {
		return err
	}
	executable := findChromeForTestingExecutable()
	if executable == "" {
		return fmt.Errorf("Chrome for Testing installation completed without a usable executable")
	}
	mcp.SetBrowserExecutablePath(executable)
	return nil
}

func (a *App) UninstallBrowserAsset() error {
	browserAssetState.Lock()
	if browserAssetState.downloading || browserAssetState.installing {
		browserAssetState.Unlock()
		return fmt.Errorf("cannot uninstall Chrome for Testing while installation is in progress")
	}
	browserAssetState.Unlock()

	chromeTranslation.Close()
	mcp.SetBrowserExecutablePath("")
	if err := os.RemoveAll(getChromeForTestingInstallDir()); err != nil {
		return fmt.Errorf("failed to remove Chrome for Testing: %w", err)
	}
	if a != nil && a.ctx != nil {
		wruntime.EventsEmit(a.ctx, "browser-asset-progress")
	}
	return nil
}
