/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package core

import (
	bundledata "dinkisstyle-chat/bundle"
	"dinkisstyle-chat/internal/promptkit"
	"dinkisstyle-chat/internal/skillkit"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const userSkillsReadme = `# User skills

Create one folder per skill and place a SKILL.md file inside it.

Example:

skills/user/my-skill/SKILL.md

Bundled skills are maintained by the application separately. Do not copy or
edit bundled skills here. Valid user skills are selected per request and become
available on the next chat request.
`

func ensureUserSkillsDir(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	readmePath := filepath.Join(dir, "README.md")
	if _, err := os.Stat(readmePath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(readmePath, []byte(userSkillsReadme), 0644)
}

func directoryOpenCommand(goos, dir string) (*exec.Cmd, error) {
	switch goos {
	case "windows":
		return exec.Command("explorer", dir), nil
	case "darwin":
		return exec.Command("open", dir), nil
	case "linux":
		return exec.Command("xdg-open", dir), nil
	default:
		return nil, fmt.Errorf("unsupported platform: %s", goos)
	}
}

// GetSkillsFolderPath returns the platform-specific writable user-skill path.
func (a *App) GetSkillsFolderPath() string {
	return getWritableSkillsDir()
}

// OpenSkillsFolder creates and opens the writable user-skill directory.
func (a *App) OpenSkillsFolder() error {
	dir := getWritableSkillsDir()
	if err := ensureUserSkillsDir(dir); err != nil {
		return fmt.Errorf("prepare skills directory: %w", err)
	}
	cmd, err := directoryOpenCommand(runtime.GOOS, dir)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open skills directory: %w", err)
	}
	return nil
}

func getBundledSkillsDir() string {
	exePath, _ := os.Executable()
	cwd, _ := os.Getwd()
	candidate := resolveBundledSkillsDir(exePath, cwd, runtime.GOOS)
	if hasBundledSkillDocuments(candidate) {
		return candidate
	}

	embeddedFallback := joinAppDataPath(skillsDirName, "builtin")
	if err := bundledata.MaterializeBuiltinSkills(embeddedFallback); err != nil {
		log.Printf("[Skills] failed to materialize embedded built-in skills: %v", err)
		return candidate
	}
	return embeddedFallback
}

func hasBundledSkillDocuments(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	matches, err := filepath.Glob(filepath.Join(dir, "*", "SKILL.md"))
	return err == nil && len(matches) > 0
}

func resolveBundledSkillsDir(exePath, cwd, goos string) string {
	var candidates []string
	if exePath != "" {
		exeDir := filepath.Dir(exePath)
		if goos == "darwin" {
			candidates = append(candidates, filepath.Join(filepath.Dir(exeDir), "Resources", skillsDirName, "builtin"))
		}
		candidates = append(candidates, filepath.Join(exeDir, skillsDirName, "builtin"))
	}
	if cwd != "" {
		candidates = append(candidates,
			filepath.Join(cwd, "bundle", skillsDirName, "builtin"),
			filepath.Join(cwd, skillsDirName, "builtin"),
		)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return filepath.Join("bundle", skillsDirName, "builtin")
}

func compileActiveSkills(userText string, toolLists ...[]promptkit.ToolDefinition) skillkit.Compilation {
	return compileChatSkills(userText, false, toolLists...)
}

func compileChatSkills(userText string, compactDiscovery bool, toolLists ...[]promptkit.ToolDefinition) skillkit.Compilation {
	var availableTools []string
	if len(toolLists) > 0 {
		availableTools = make([]string, 0, len(toolLists[0]))
		for _, tool := range toolLists[0] {
			availableTools = append(availableTools, tool.Name)
		}
	}
	userDir := getWritableSkillsDir()
	var setupDiagnostic *skillkit.Diagnostic
	if err := ensureUserSkillsDir(userDir); err != nil {
		setupDiagnostic = &skillkit.Diagnostic{Path: userDir, Message: err.Error()}
	}
	baseCfg := skillkit.Config{
		BuiltinDir:       getBundledSkillsDir(),
		AvailableTools:   availableTools,
		UserDir:          userDir,
		CompactDiscovery: compactDiscovery,
	}
	if !compactDiscovery {
		baseCfg.CompactRest = true
		baseCfg.FullSkillLimit = 2
		discovered, _ := skillkit.Discover(baseCfg)
		if len(availableTools) > 0 {
			availSet := make(map[string]bool, len(availableTools))
			for _, name := range availableTools {
				if trimmed := strings.TrimSpace(name); trimmed != "" {
					availSet[trimmed] = true
				}
			}
			filteredDiscovered := make([]skillkit.Skill, 0, len(discovered))
			for _, s := range discovered {
				ok := true
				for _, req := range s.RequiresTools {
					if trimmed := strings.TrimSpace(req); trimmed != "" && !availSet[trimmed] {
						ok = false
						break
					}
				}
				if ok {
					filteredDiscovered = append(filteredDiscovered, s)
				}
			}
			discovered = filteredDiscovered
		}
		narrowing := scoreChatSkillsWithJev(userText, discovered)
		if narrowing.Evaluated {
			baseCfg.PreferredNamespaces = narrowing.Scores
			baseCfg.NoSkillConfidence = narrowing.NoSkillProb
			AddDebugTrace("chat", "jev.skill_narrowing", "Ranked skills with local EmbeddingGemma 2 decision model", map[string]interface{}{
				"discovered":    len(discovered),
				"selected":      narrowing.Selected,
				"no_skill_prob": narrowing.NoSkillProb,
				"full_limit":    baseCfg.FullSkillLimit,
				"elapsed_ms":    narrowing.ElapsedMS,
			})
		}
	}
	result := skillkit.LoadAndCompile(baseCfg, userText)
	if setupDiagnostic != nil {
		result.Diagnostics = append(result.Diagnostics, *setupDiagnostic)
	}
	for _, diagnostic := range result.Diagnostics {
		log.Printf("[Skills] %s: %s", diagnostic.Path, diagnostic.Message)
	}
	return result
}

func handleSkillCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	skills, _ := skillkit.Discover(skillkit.Config{BuiltinDir: getBundledSkillsDir(), UserDir: getWritableSkillsDir()})
	type catalogEntry struct {
		Namespace   string `json:"namespace"`
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Description string `json:"description"`
	}
	catalog := make([]catalogEntry, 0, len(skills))
	for _, skill := range skills {
		catalog = append(catalog, catalogEntry{skill.Namespace, skill.Name, skill.DisplayName, skill.Description})
	}
	sort.Slice(catalog, func(i, j int) bool {
		return catalog[i].Name < catalog[j].Name || (catalog[i].Name == catalog[j].Name && catalog[i].Namespace < catalog[j].Namespace)
	})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(catalog)
}
