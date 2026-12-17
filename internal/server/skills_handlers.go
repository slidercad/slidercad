package server

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/skills"
)

const (
	skillZipFilename   = skills.SkillName + "-skill.zip"
	skillBackupDirName = "skill-backups"
)

type skillsStatusResponse struct {
	HasDesktop       bool                  `json:"has_desktop"`
	Targets          []skills.TargetStatus `json:"targets"`
	HasUpdates       bool                  `json:"has_updates"`
	EmbeddedHash     string                `json:"embedded_hash"`
	DismissedHash    string                `json:"dismissed_hash,omitempty"`
	AppVersion       string                `json:"app_version"`
	Build123dVersion string                `json:"build123d_version"`
}

// SetSkillAssets configures the embedded modeling skill filesystem.
// msgSkillInstallUnavailable is the desktop_unavailable message for skill installs.
const msgSkillInstallUnavailable = "Skill installation is unavailable in server mode"

func (s *Server) SetSkillAssets(skillFS fs.FS) {
	s.skillFS = skillFS
}

func (s *Server) requireSkill(w http.ResponseWriter) (fs.FS, bool) {
	if s.skillFS == nil {
		writeError(w, http.StatusInternalServerError, "skill_unavailable", "Embedded agent skill is not configured")
		return nil, false
	}
	return s.skillFS, true
}

// requireSkillHash returns the embedded skill together with its content hash.
func (s *Server) requireSkillHash(w http.ResponseWriter) (fs.FS, string, bool) {
	skillFS, ok := s.requireSkill(w)
	if !ok {
		return nil, "", false
	}
	hash, err := skills.ContentHash(skillFS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "skill_unavailable", err.Error())
		return nil, "", false
	}
	return skillFS, hash, true
}

func requireHomeDir(w http.ResponseWriter) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "home_unavailable", err.Error())
		return "", false
	}
	return home, true
}

// skillInstallOptions keeps backups in SliderCAD's own config folder, where no
// agent will mistake them for installed skills.
func (s *Server) skillInstallOptions(w http.ResponseWriter, replaceModified, backupModified bool) (skills.InstallOptions, bool) {
	configDir, err := config.ConfigDir()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "skill_install_failed", err.Error())
		return skills.InstallOptions{}, false
	}
	return skills.InstallOptions{
		AppVersion:      s.Version(),
		ReplaceModified: replaceModified,
		BackupModified:  backupModified,
		BackupDir:       filepath.Join(configDir, skillBackupDirName),
	}, true
}

// writeSkillInstallError reports a failed install. A link is listed ahead of a
// local change because replacing cannot clear it.
func writeSkillInstallError(w http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "skill_install_failed"
	switch {
	case errors.Is(err, skills.ErrUnknownTarget):
		status, code = http.StatusBadRequest, "invalid_target"
	case errors.Is(err, skills.ErrSymlink):
		status, code = http.StatusConflict, "symlink_not_allowed"
	case errors.Is(err, skills.ErrModified):
		status, code = http.StatusConflict, "skill_modified"
	case errors.Is(err, skills.ErrMissingDir):
		status, code = http.StatusConflict, "folder_missing"
	}
	writeError(w, status, code, err.Error())
}

// baseSkillsStatus describes the bundled skill without touching the host home
// directory.
func (s *Server) baseSkillsStatus(embeddedHash string) skillsStatusResponse {
	return skillsStatusResponse{
		Targets:          []skills.TargetStatus{},
		EmbeddedHash:     embeddedHash,
		AppVersion:       s.Version(),
		Build123dVersion: skills.Build123dVersion,
	}
}

func (s *Server) desktopSkillsStatus(homeDir, embeddedHash string) skillsStatusResponse {
	cfg := s.cfgStore.Get()
	status := s.baseSkillsStatus(embeddedHash)
	status.HasDesktop = true
	status.Targets = append(
		skills.Inspect(homeDir, embeddedHash),
		skills.InspectCustom(cfg.CustomSkillDirs, homeDir, embeddedHash)...,
	)
	skills.LinkTargets(status.Targets)
	status.HasUpdates = slices.ContainsFunc(status.Targets, func(t skills.TargetStatus) bool {
		return t.Status == skills.StatusUpdateAvailable
	})
	status.DismissedHash = cfg.DismissedSkillHash
	return status
}

// statusAfterInstall reports the new target states and forgets a dismissed
// update notice once nothing is out of date.
func (s *Server) statusAfterInstall(homeDir, embeddedHash string) skillsStatusResponse {
	status := s.desktopSkillsStatus(homeDir, embeddedHash)
	if status.HasUpdates || status.DismissedHash == "" {
		return status
	}
	if _, err := s.cfgStore.Update(func(c *config.Config) {
		c.DismissedSkillHash = ""
	}); err != nil {
		// The install itself succeeded, so this must not fail the request.
		log.Printf("Failed to clear dismissed skill hash: %v", err)
		return status
	}
	status.DismissedHash = ""
	return status
}

func (s *Server) handleSkillsStatus(w http.ResponseWriter, r *http.Request) {
	_, hash, ok := s.requireSkillHash(w)
	if !ok {
		return
	}
	if !s.hasDesktop() {
		writeJSON(w, http.StatusOK, s.baseSkillsStatus(hash))
		return
	}
	home, ok := requireHomeDir(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.desktopSkillsStatus(home, hash))
}

func (s *Server) handleSkillsInstall(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSkillInstallUnavailable) {
		return
	}
	skillFS, hash, ok := s.requireSkillHash(w)
	if !ok {
		return
	}
	// replace_modified is the user's consent to overwrite a copy with local
	// changes; it stays separate from the optional backup so a copy that became
	// modified after the user last looked is never replaced unasked.
	var req struct {
		TargetIDs       []string `json:"target_ids"`
		ReplaceModified bool     `json:"replace_modified"`
		BackupModified  bool     `json:"backup_modified"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if len(req.TargetIDs) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_target", "Select at least one agent")
		return
	}
	home, ok := requireHomeDir(w)
	if !ok {
		return
	}
	opts, ok := s.skillInstallOptions(w, req.ReplaceModified, req.BackupModified)
	if !ok {
		return
	}

	results, err := skills.InstallToTargets(skillFS, home, s.cfgStore.Get().CustomSkillDirs, req.TargetIDs, opts)
	if err != nil {
		writeSkillInstallError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"results": results,
		"status":  s.statusAfterInstall(home, hash),
	})
}

func (s *Server) handleSkillsInstallCustom(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSkillInstallUnavailable) {
		return
	}
	skillFS, hash, ok := s.requireSkillHash(w)
	if !ok {
		return
	}
	// The destination only ever comes from the native dialog, never the client.
	home, ok := requireHomeDir(w)
	if !ok {
		return
	}

	dir, err := s.dialogs.ChooseDirectory("Select Agent Skills Folder", home)
	if err != nil && !isDialogCancelError(err) {
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if err != nil || strings.TrimSpace(dir) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": true})
		return
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}

	dest := skills.ResolveCustomDest(absDir)
	inspectStatus, inspectErr := skills.InspectCustomDir(dest, hash)
	if errors.Is(inspectErr, skills.ErrSymlink) {
		writeSkillInstallError(w, inspectErr)
		return
	}
	if inspectStatus == skills.StatusMissing {
		writeError(w, http.StatusBadRequest, "invalid_path", "Selected folder does not exist")
		return
	}

	builtInID, isBuiltIn := skills.MatchBuiltInTarget(home, dest)
	targetID := builtInID
	if !isBuiltIn {
		targetID = skills.CustomTargetID(dest)
	}
	persistCustomDir := func() bool {
		if isBuiltIn {
			return true
		}
		if _, err := s.cfgStore.Update(func(c *config.Config) {
			c.CustomSkillDirs = append(c.CustomSkillDirs, dest)
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
			return false
		}
		return true
	}

	switch {
	case inspectStatus == skills.StatusUpToDate:
		if !persistCustomDir() {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"cancelled": false,
			"action":    "tracked",
			"result":    skills.InstallResult{TargetID: targetID, Path: dest},
			"status":    s.statusAfterInstall(home, hash),
		})
	// A folder with local changes is tracked, never overwritten on adding: the
	// user replaces it from the list, where they choose whether to back it up.
	case inspectStatus == skills.StatusModified:
		if !persistCustomDir() {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"cancelled": false,
			"action":    "modified",
			"result":    skills.InstallResult{TargetID: targetID, Path: dest},
			"status":    s.desktopSkillsStatus(home, hash),
		})
	default:
		opts, ok := s.skillInstallOptions(w, false, false)
		if !ok {
			return
		}
		installed, err := skills.InstallToDir(skillFS, absDir, opts)
		if err != nil {
			writeSkillInstallError(w, err)
			return
		}
		installed.TargetID = targetID
		if !persistCustomDir() {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"cancelled": false,
			"action":    "installed",
			"result":    installed,
			"status":    s.statusAfterInstall(home, hash),
		})
	}
}

func (s *Server) handleSkillsRemoveCustom(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSkillInstallUnavailable) {
		return
	}
	_, hash, ok := s.requireSkillHash(w)
	if !ok {
		return
	}
	var req struct {
		TargetID string `json:"target_id"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	targetID := strings.TrimSpace(req.TargetID)
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "invalid_target", "Missing custom folder ID")
		return
	}
	home, ok := requireHomeDir(w)
	if !ok {
		return
	}

	found := false
	if _, err := s.cfgStore.Update(func(c *config.Config) {
		kept := make([]string, 0, len(c.CustomSkillDirs))
		for _, dir := range c.CustomSkillDirs {
			if skills.CustomTargetID(skills.ResolveCustomDest(dir)) == targetID {
				found = true
				continue
			}
			kept = append(kept, dir)
		}
		c.CustomSkillDirs = kept
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusBadRequest, "invalid_target", "Unknown custom skill folder")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": s.statusAfterInstall(home, hash),
	})
}

func (s *Server) handleSkillsSaveZip(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSkillInstallUnavailable) {
		return
	}
	skillFS, ok := s.requireSkill(w)
	if !ok {
		return
	}
	home, ok := requireHomeDir(w)
	if !ok {
		return
	}

	outPath, err := s.dialogs.SaveFile("Save SliderCAD Modeling Skill", home, skillZipFilename, "ZIP Archive", "*.zip")
	if err != nil && !isDialogCancelError(err) {
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if err != nil || strings.TrimSpace(outPath) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": true})
		return
	}
	absPath, err := filepath.Abs(outPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	if err := rejectSymlinkTarget(absPath); err != nil {
		if errors.Is(err, errSymlinkNotAllowed) {
			writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "skill_zip_failed", err.Error())
		return
	}

	data, err := skills.BuildZip(skillFS, s.Version())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "skill_zip_failed", err.Error())
		return
	}
	if err := fsutil.WriteFileAtomic(absPath, data, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, "skill_zip_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": false, "path": absPath})
}

func (s *Server) handleSkillsDownload(w http.ResponseWriter, r *http.Request) {
	skillFS, ok := s.requireSkill(w)
	if !ok {
		return
	}
	data, err := skills.BuildZip(skillFS, s.Version())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "skill_zip_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+skillZipFilename+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if _, err := w.Write(data); err != nil {
		log.Printf("skill download error: %v", err)
	}
}

func (s *Server) handleSkillsDismissUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSkillInstallUnavailable) {
		return
	}
	_, hash, ok := s.requireSkillHash(w)
	if !ok {
		return
	}
	home, ok := requireHomeDir(w)
	if !ok {
		return
	}
	if _, err := s.cfgStore.Update(func(c *config.Config) {
		c.DismissedSkillHash = hash
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": s.desktopSkillsStatus(home, hash),
	})
}
