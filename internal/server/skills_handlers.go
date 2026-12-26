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
	"github.com/slidercad/slidercad/internal/skills"
)

const (
	skillZipFilename   = skills.SkillName + "-skill.zip"
	skillBackupDirName = "skill-backups"
)

//ts:export
type skillsStatusResponse struct {
	Targets       []skills.TargetStatus `json:"targets"`
	HasUpdates    bool                  `json:"has_updates"`
	EmbeddedHash  string                `json:"embedded_hash"`
	DismissedHash string                `json:"dismissed_hash,omitempty"`
}

// skillAddAction is what adding a skill folder did with it.
type skillAddAction string

const (
	skillInstalled skillAddAction = "installed"
	skillTracked   skillAddAction = "tracked"
	// skillModified marks a folder with local changes, which is tracked and left alone.
	skillModified skillAddAction = "modified"
)

// skillInstallRequest names the targets to install into. ReplaceIDs are those the user saw with
// local changes and chose to replace, so a copy that changed after they last looked is never
// replaced unasked; BackupIDs are those to copy aside first.
//
//ts:export
type skillInstallRequest struct {
	TargetIDs  []string `json:"target_ids"`
	ReplaceIDs []string `json:"replace_ids"`
	BackupIDs  []string `json:"backup_ids"`
}

//ts:export
type skillInstallResponse struct {
	OK      bool                   `json:"ok"`
	Results []skills.InstallResult `json:"results"`
	Status  skillsStatusResponse   `json:"status"`
}

// skillInstallCustomResponse reports adding a folder chosen in a native dialog. Nothing but
// cancelled is set when the user chose none.
//
//ts:export
type skillInstallCustomResponse struct {
	OK        bool                  `json:"ok"`
	Cancelled bool                  `json:"cancelled"`
	Action    skillAddAction        `json:"action,omitempty"`
	Result    *skills.InstallResult `json:"result,omitempty"`
	Status    *skillsStatusResponse `json:"status,omitempty"`
}

//ts:export
type skillRemoveRequest struct {
	TargetID string `json:"target_id"`
}

// skillChangeResponse answers stopping to track a folder, or dismissing the update notice.
//
//ts:export
type skillChangeResponse struct {
	OK     bool                 `json:"ok"`
	Status skillsStatusResponse `json:"status"`
}

// msgSkillInstallUnavailable is the desktop_unavailable message for skill installs.
const msgSkillInstallUnavailable = "Skill installation is unavailable in server mode"

// SetSkillAssets configures the embedded modeling skill filesystem.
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
func (s *Server) skillInstallOptions(w http.ResponseWriter, replaceIDs, backupIDs []string) (skills.InstallOptions, bool) {
	configDir, err := config.ConfigDir()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "skill_install_failed", err.Error())
		return skills.InstallOptions{}, false
	}
	return skills.InstallOptions{
		AppVersion: s.Version(),
		ReplaceIDs: replaceIDs,
		BackupIDs:  backupIDs,
		BackupDir:  filepath.Join(configDir, skillBackupDirName),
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

func (s *Server) desktopSkillsStatus(homeDir, embeddedHash string) skillsStatusResponse {
	cfg := s.cfgStore.Get()
	targets := append(
		skills.Inspect(homeDir, embeddedHash),
		skills.InspectCustom(cfg.CustomSkillDirs, homeDir, embeddedHash)...,
	)
	skills.LinkTargets(targets)
	return skillsStatusResponse{
		Targets: targets,
		HasUpdates: slices.ContainsFunc(targets, func(t skills.TargetStatus) bool {
			return t.Status == skills.StatusUpdateAvailable
		}),
		EmbeddedHash:  embeddedHash,
		DismissedHash: cfg.DismissedSkillHash,
	}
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
		// A server build says nothing about the host's home folder.
		writeJSON(w, http.StatusOK, skillsStatusResponse{Targets: []skills.TargetStatus{}, EmbeddedHash: hash})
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
	var req skillInstallRequest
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
	opts, ok := s.skillInstallOptions(w, req.ReplaceIDs, req.BackupIDs)
	if !ok {
		return
	}

	results, err := skills.InstallToTargets(skillFS, home, s.cfgStore.Get().CustomSkillDirs, req.TargetIDs, opts)
	if err != nil {
		writeSkillInstallError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, skillInstallResponse{OK: true, Results: results, Status: s.statusAfterInstall(home, hash)})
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
	if err != nil {
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if strings.TrimSpace(dir) == "" {
		writeJSON(w, http.StatusOK, skillInstallCustomResponse{OK: true, Cancelled: true})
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

	targetID, isBuiltIn := skills.MatchBuiltInTarget(home, dest)
	if !isBuiltIn {
		targetID = skills.CustomTargetID(dest)
	}
	action, result := skillTracked, skills.InstallResult{TargetID: targetID, Path: dest}
	switch inspectStatus {
	case skills.StatusUpToDate:
	case skills.StatusModified:
		// A folder with local changes is tracked, never overwritten on adding: the
		// user replaces it from the list, where they choose whether to back it up.
		action = skillModified
	default:
		opts, ok := s.skillInstallOptions(w, nil, nil)
		if !ok {
			return
		}
		installed, err := skills.InstallToDir(skillFS, absDir, opts)
		if err != nil {
			writeSkillInstallError(w, err)
			return
		}
		installed.TargetID = targetID
		action, result = skillInstalled, installed
	}
	if !isBuiltIn {
		if _, ok := s.updateConfig(w, func(c *config.Config) { c.CustomSkillDirs = append(c.CustomSkillDirs, dest) }); !ok {
			return
		}
	}
	status := s.statusAfterInstall(home, hash)
	writeJSON(w, http.StatusOK, skillInstallCustomResponse{OK: true, Action: action, Result: &result, Status: &status})
}

func (s *Server) handleSkillsRemoveCustom(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgSkillInstallUnavailable) {
		return
	}
	_, hash, ok := s.requireSkillHash(w)
	if !ok {
		return
	}
	var req skillRemoveRequest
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
	if _, ok := s.updateConfig(w, func(c *config.Config) {
		c.CustomSkillDirs = slices.DeleteFunc(c.CustomSkillDirs, func(dir string) bool {
			match := skills.CustomTargetID(skills.ResolveCustomDest(dir)) == targetID
			found = found || match
			return match
		})
	}); !ok {
		return
	}
	if !found {
		writeError(w, http.StatusBadRequest, "invalid_target", "Unknown custom skill folder")
		return
	}
	writeJSON(w, http.StatusOK, skillChangeResponse{OK: true, Status: s.statusAfterInstall(home, hash)})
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
	if _, ok := s.updateConfig(w, func(c *config.Config) { c.DismissedSkillHash = hash }); !ok {
		return
	}
	writeJSON(w, http.StatusOK, skillChangeResponse{OK: true, Status: s.desktopSkillsStatus(home, hash)})
}
