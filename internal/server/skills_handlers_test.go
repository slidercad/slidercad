package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/skills"
)

type skillsTestResponse struct {
	OK        bool                   `json:"ok"`
	Code      string                 `json:"code"`
	Cancelled bool                   `json:"cancelled"`
	Action    string                 `json:"action"`
	Path      string                 `json:"path"`
	Result    *skills.InstallResult  `json:"result"`
	Results   []skills.InstallResult `json:"results"`
	Status    skillsStatusResponse   `json:"status"`
}

func serveSkills(t *testing.T, srv *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(method, target, strings.NewReader(body)))
	return rec
}

func postSkills(t *testing.T, srv *Server, target, body string, wantStatus int) skillsTestResponse {
	t.Helper()
	rec := serveSkills(t, srv, http.MethodPost, target, body)
	if rec.Code != wantStatus {
		t.Fatalf("POST %s status = %d, want %d: %s", target, rec.Code, wantStatus, rec.Body.String())
	}
	var resp skillsTestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode %s: %v", target, err)
	}
	return resp
}

func getSkillsStatus(t *testing.T, srv *Server) skillsStatusResponse {
	t.Helper()
	rec := serveSkills(t, srv, http.MethodGet, "/api/skills/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/skills/status = %d: %s", rec.Code, rec.Body.String())
	}
	var resp skillsStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	return resp
}

func targetStatus(t *testing.T, status skillsStatusResponse, id string) skills.TargetStatus {
	t.Helper()
	for _, target := range status.Targets {
		if target.ID == id {
			return target
		}
	}
	t.Fatalf("target %q missing from status", id)
	return skills.TargetStatus{}
}

func testHomeDir(t *testing.T) string {
	t.Helper()
	// newTestServer has already redirected HOME and USERPROFILE to a temp dir.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	return home
}

// installStaleSkill leaves a clean install of an older skill in a target.
func installStaleSkill(t *testing.T, targetID string) {
	t.Helper()
	old := fstest.MapFS{
		"SKILL.md": &fstest.MapFile{Data: []byte("# stale skill\n")},
	}
	opts := skills.InstallOptions{AppVersion: "0.0.0"}
	if _, err := skills.InstallToTargets(old, testHomeDir(t), nil, []string{targetID}, opts); err != nil {
		t.Fatalf("install stale skill: %v", err)
	}
}

func setDismissedHash(t *testing.T, srv *Server, hash string) {
	t.Helper()
	if _, err := srv.cfgStore.Update(func(c *config.Config) { c.DismissedSkillHash = hash }); err != nil {
		t.Fatalf("update config: %v", err)
	}
}

func persistedDismissedHash(t *testing.T) string {
	t.Helper()
	store, err := config.NewStore()
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store.Get().DismissedSkillHash
}

func assertBackupLocation(t *testing.T, backupPath string) {
	t.Helper()
	configDir, err := config.ConfigDir()
	if err != nil {
		t.Fatalf("ConfigDir: %v", err)
	}
	if filepath.Dir(backupPath) != filepath.Join(configDir, "skill-backups") {
		t.Fatalf("backup %q is not under SliderCAD's config folder", backupPath)
	}
	if _, err := os.Stat(filepath.Join(backupPath, "SKILL.md")); err != nil {
		t.Fatalf("backup is incomplete: %v", err)
	}
}

func assertSkillZip(t *testing.T, data []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"SKILL.md", "references/model_contract.md", skills.ManifestName} {
		if !names[skills.SkillName+"/"+want] {
			t.Fatalf("zip is missing %s: %v", want, names)
		}
	}
}

func TestSkillsStatusAndInstall(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	home := testHomeDir(t)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	status := getSkillsStatus(t, srv)
	if !status.HasDesktop || status.HasUpdates || len(status.Targets) != 7 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if !strings.HasPrefix(status.EmbeddedHash, "sha256:") || status.Build123dVersion != skills.Build123dVersion || status.AppVersion != "dev" {
		t.Fatalf("unexpected status metadata: %+v", status)
	}
	if claude := targetStatus(t, status, "claude"); !claude.Detected || claude.Status != skills.StatusNotInstalled {
		t.Fatalf("unexpected claude target: %+v", claude)
	}

	resp := postSkills(t, srv, "/api/skills/install", `{"target_ids":["claude","agents","claude"]}`, http.StatusOK)
	if !resp.OK || len(resp.Results) != 2 || resp.Results[0].TargetID != "claude" {
		t.Fatalf("unexpected install response: %+v", resp)
	}
	dest := filepath.Join(home, ".claude", "skills", skills.SkillName)
	if resp.Results[0].Path != dest {
		t.Fatalf("path = %q, want %q", resp.Results[0].Path, dest)
	}
	if _, err := os.Stat(filepath.Join(dest, "references", "model_contract.md")); err != nil {
		t.Fatalf("installed skill is incomplete: %v", err)
	}
	if got := targetStatus(t, resp.Status, "claude").Status; got != skills.StatusUpToDate {
		t.Fatalf("status after install = %s", got)
	}

	// One modified target fails the whole request before anything is written.
	if err := os.WriteFile(filepath.Join(dest, "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["codex","claude"]}`, http.StatusConflict)
	if resp.OK || resp.Code != "skill_modified" {
		t.Fatalf("unexpected conflict response: %+v", resp)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "SKILL.md")); err != nil || string(data) != "mine\n" {
		t.Fatalf("modified copy was overwritten: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("unblocked target was written despite the conflict")
	}

	// A backup alone is not consent to replace, nor is consent for another target.
	postSkills(t, srv, "/api/skills/install", `{"target_ids":["claude"],"backup_ids":["claude"]}`, http.StatusConflict)
	postSkills(t, srv, "/api/skills/install", `{"target_ids":["claude"],"replace_ids":["codex"]}`, http.StatusConflict)

	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["claude"],"replace_ids":["claude"],"backup_ids":["claude"]}`, http.StatusOK)
	if !resp.OK || len(resp.Results) != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	assertBackupLocation(t, resp.Results[0].BackupPath)

	// Replacing without a backup is the user's choice too.
	if err := os.WriteFile(filepath.Join(dest, "SKILL.md"), []byte("mine again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["claude"],"replace_ids":["claude"]}`, http.StatusOK)
	if !resp.OK || len(resp.Results) != 1 || resp.Results[0].BackupPath != "" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if got := targetStatus(t, resp.Status, "claude").Status; got != skills.StatusUpToDate {
		t.Fatalf("status after replace = %s", got)
	}
}

func TestSkillsInstallFailureStatus(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	// A file where the agent folder belongs makes the write itself fail.
	if err := os.WriteFile(filepath.Join(testHomeDir(t), ".codex"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	resp := postSkills(t, srv, "/api/skills/install", `{"target_ids":["codex"]}`, http.StatusInternalServerError)
	if resp.OK || resp.Code != "skill_install_failed" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestSkillsInstallRejectsBadTargets(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	home := testHomeDir(t)

	for _, body := range []string{`{}`, `{"target_ids":[]}`, `{"target_ids":["nope"]}`, `{"target_ids":["claude","nope"]}`} {
		if resp := postSkills(t, srv, "/api/skills/install", body, http.StatusBadRequest); resp.Code != "invalid_target" {
			t.Fatalf("body %s: code = %q", body, resp.Code)
		}
	}
	if resp := postSkills(t, srv, "/api/skills/install", "", http.StatusBadRequest); resp.Code != "invalid_json" {
		t.Fatalf("empty body code = %q", resp.Code)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Fatalf("rejected request wrote to the home directory")
	}
}

func TestSkillsDismissedHashAndUpdates(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	installStaleSkill(t, "claude")
	installStaleSkill(t, "codex")

	status := getSkillsStatus(t, srv)
	if !status.HasUpdates || status.DismissedHash != "" || targetStatus(t, status, "claude").Status != skills.StatusUpdateAvailable {
		t.Fatalf("expected pending update: %+v", status)
	}

	resp := postSkills(t, srv, "/api/skills/dismiss-update", "", http.StatusOK)
	if !resp.OK || resp.Status.DismissedHash != status.EmbeddedHash || !resp.Status.HasUpdates || !resp.Status.HasDesktop {
		t.Fatalf("unexpected dismiss response: %+v", resp)
	}
	if got := persistedDismissedHash(t); got != status.EmbeddedHash {
		t.Fatalf("persisted dismissed hash = %q", got)
	}

	// Another target is still stale, so the dismissal stays.
	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["claude"]}`, http.StatusOK)
	if !resp.Status.HasUpdates || resp.Status.DismissedHash == "" || persistedDismissedHash(t) == "" {
		t.Fatalf("dismissal cleared too early: %+v", resp.Status)
	}

	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["codex"]}`, http.StatusOK)
	if resp.Status.HasUpdates || resp.Status.DismissedHash != "" || persistedDismissedHash(t) != "" {
		t.Fatalf("dismissal not cleared: %+v", resp.Status)
	}
}

func TestSkillsInstallCustom(t *testing.T) {
	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	setDismissedHash(t, srv, "sha256:old")

	if resp := postSkills(t, srv, "/api/skills/install-custom", "", http.StatusOK); !resp.OK || !resp.Cancelled {
		t.Fatalf("expected cancelled, got %+v", resp)
	}
	dialogs.dirErr = os.ErrPermission
	if resp := postSkills(t, srv, "/api/skills/install-custom", `{}`, http.StatusInternalServerError); resp.Code != "dialog_error" {
		t.Fatalf("code = %q", resp.Code)
	}
	dialogs.dirErr = nil

	chosen, ignored := t.TempDir(), t.TempDir()
	dialogs.dirPath = chosen
	body, err := json.Marshal(map[string]any{"path": ignored})
	if err != nil {
		t.Fatal(err)
	}
	resp := postSkills(t, srv, "/api/skills/install-custom", string(body), http.StatusOK)
	dest := filepath.Join(chosen, skills.SkillName)
	customID := skills.CustomTargetID(dest)
	if !resp.OK || resp.Cancelled || resp.Action != "installed" || resp.Result == nil || resp.Result.Path != dest || resp.Result.TargetID != customID {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if entries, err := os.ReadDir(ignored); err != nil || len(entries) != 0 {
		t.Fatalf("client-supplied path was used: %v %v", entries, err)
	}
	if resp.Status.DismissedHash != "" || persistedDismissedHash(t) != "" {
		t.Fatalf("dismissal not cleared with nothing stale")
	}
	if ts := targetStatus(t, resp.Status, customID); !ts.Custom || ts.Status != skills.StatusUpToDate || ts.Path != dest {
		t.Fatalf("custom target missing from status: %+v", ts)
	}

	// Picking an already up-to-date folder tracks it without error.
	resp = postSkills(t, srv, "/api/skills/install-custom", `{}`, http.StatusOK)
	if !resp.OK || resp.Action != "tracked" || resp.Result == nil || resp.Result.TargetID != customID {
		t.Fatalf("expected tracked action, got %+v", resp)
	}

	// Picking a modified folder tracks it without overwriting.
	if err := os.WriteFile(filepath.Join(dest, "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp = postSkills(t, srv, "/api/skills/install-custom", `{}`, http.StatusOK)
	if !resp.OK || resp.Action != "modified" || targetStatus(t, resp.Status, customID).Status != skills.StatusModified {
		t.Fatalf("expected modified action, got %+v", resp)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "SKILL.md")); err != nil || string(data) != "mine\n" {
		t.Fatalf("modified custom copy was overwritten: %q %v", data, err)
	}
	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["`+customID+`"],"replace_ids":["`+customID+`"],"backup_ids":["`+customID+`"]}`, http.StatusOK)
	if len(resp.Results) != 1 {
		t.Fatalf("expected backup install result, got %+v", resp)
	}
	assertBackupLocation(t, resp.Results[0].BackupPath)

	// Picking a built-in agent skills folder does not duplicate it into custom_skill_dirs.
	claudeSkills := filepath.Join(testHomeDir(t), ".claude", "skills")
	if err := os.MkdirAll(claudeSkills, 0o755); err != nil {
		t.Fatal(err)
	}
	dialogs.dirPath = claudeSkills
	resp = postSkills(t, srv, "/api/skills/install-custom", `{}`, http.StatusOK)
	if resp.Result == nil || resp.Result.TargetID != "claude" {
		t.Fatalf("expected built-in target claude, got %+v", resp)
	}
	if got := srv.cfgStore.Get().CustomSkillDirs; len(got) != 1 || got[0] != dest {
		t.Fatalf("built-in target was added to CustomSkillDirs: %v", got)
	}

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}
	dialogs.dirPath = link
	if resp := postSkills(t, srv, "/api/skills/install-custom", `{}`, http.StatusConflict); resp.Code != "symlink_not_allowed" {
		t.Fatalf("code = %q", resp.Code)
	}
	if got := srv.cfgStore.Get().CustomSkillDirs; len(got) != 1 {
		t.Fatalf("symlinked folder was persisted to CustomSkillDirs: %v", got)
	}
}

func TestSkillsCustomLifecycleAndRemove(t *testing.T) {
	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)

	customParent := filepath.Join(t.TempDir(), "dotfiles", "skills")
	if err := os.MkdirAll(customParent, 0o755); err != nil {
		t.Fatal(err)
	}
	dialogs.dirPath = customParent
	resp := postSkills(t, srv, "/api/skills/install-custom", `{}`, http.StatusOK)
	customID := resp.Result.TargetID
	dest := resp.Result.Path

	// Overwrite with a valid stale skill manifest to simulate an available update.
	old := fstest.MapFS{"SKILL.md": &fstest.MapFile{Data: []byte("# stale custom skill\n")}}
	if _, err := skills.InstallToDir(old, customParent, skills.InstallOptions{AppVersion: "0.0.0"}); err != nil {
		t.Fatal(err)
	}

	status := getSkillsStatus(t, srv)
	if !status.HasUpdates || targetStatus(t, status, customID).Status != skills.StatusUpdateAvailable {
		t.Fatalf("expected custom update_available: %+v", status)
	}

	// Update through /api/skills/install using the server-issued custom ID.
	resp = postSkills(t, srv, "/api/skills/install", `{"target_ids":["`+customID+`"]}`, http.StatusOK)
	if !resp.OK || len(resp.Results) != 1 || resp.Results[0].TargetID != customID {
		t.Fatalf("unexpected custom update response: %+v", resp)
	}
	if resp.Status.HasUpdates || targetStatus(t, resp.Status, customID).Status != skills.StatusUpToDate {
		t.Fatalf("expected custom up_to_date after install: %+v", resp.Status)
	}

	// Remove from tracked list without deleting files on disk.
	resp = postSkills(t, srv, "/api/skills/custom/remove", `{"target_id":"`+customID+`"}`, http.StatusOK)
	if !resp.OK || len(srv.cfgStore.Get().CustomSkillDirs) != 0 {
		t.Fatalf("expected custom dir removed from config: %+v", resp)
	}
	for _, target := range resp.Status.Targets {
		if target.ID == customID {
			t.Fatalf("removed custom target still present in status")
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "SKILL.md")); err != nil {
		t.Fatalf("removing custom target deleted files on disk: %v", err)
	}

	// Unknown ID is rejected.
	if resp := postSkills(t, srv, "/api/skills/custom/remove", `{"target_id":"custom:deadbeef"}`, http.StatusBadRequest); resp.Code != "invalid_target" {
		t.Fatalf("code = %q, want invalid_target", resp.Code)
	}
}

func TestSkillsSaveZip(t *testing.T) {
	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	home := testHomeDir(t)

	if resp := postSkills(t, srv, "/api/skills/save-zip", "", http.StatusOK); !resp.OK || !resp.Cancelled {
		t.Fatalf("expected cancelled, got %+v", resp)
	}
	if dialogs.lastSaveDir != home || dialogs.lastSave != "slidercad-modeling-skill.zip" {
		t.Fatalf("dialog defaults = %q %q", dialogs.lastSaveDir, dialogs.lastSave)
	}

	out := filepath.Join(t.TempDir(), "skill.zip")
	dialogs.savePath = out
	resp := postSkills(t, srv, "/api/skills/save-zip", "", http.StatusOK)
	if !resp.OK || resp.Cancelled || resp.Path != out {
		t.Fatalf("unexpected response: %+v", resp)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	assertSkillZip(t, data)

	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link.zip")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}
	dialogs.savePath = link
	if resp := postSkills(t, srv, "/api/skills/save-zip", "", http.StatusConflict); resp.Code != "symlink_not_allowed" {
		t.Fatalf("code = %q", resp.Code)
	}
	if data, err := os.ReadFile(secret); err != nil || string(data) != "keep" {
		t.Fatalf("symlink target overwritten: %q %v", data, err)
	}
}

func TestSkillsServerMode(t *testing.T) {
	srv := newTestServer(t, nil)
	home := testHomeDir(t)
	installStaleSkill(t, "claude")

	rec := serveSkills(t, srv, http.MethodGet, "/api/skills/status", "")
	if !strings.Contains(rec.Body.String(), `"targets":[]`) {
		t.Fatalf("expected empty targets array: %s", rec.Body.String())
	}
	status := getSkillsStatus(t, srv)
	if status.HasDesktop || status.HasUpdates || status.EmbeddedHash == "" || status.AppVersion == "" || status.Build123dVersion == "" {
		t.Fatalf("unexpected server-mode status: %+v", status)
	}

	for _, target := range []string{
		"/api/skills/install",
		"/api/skills/install-custom",
		"/api/skills/custom/remove",
		"/api/skills/save-zip",
		"/api/skills/dismiss-update",
	} {
		if resp := postSkills(t, srv, target, `{"target_ids":["codex"]}`, http.StatusBadRequest); resp.Code != "desktop_unavailable" {
			t.Fatalf("%s code = %q", target, resp.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("server mode wrote to the home directory")
	}

	rec = serveSkills(t, srv, http.MethodGet, "/api/skills/download", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="slidercad-modeling-skill.zip"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	assertSkillZip(t, rec.Body.Bytes())
}

func TestSkillsUnavailable(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	srv.SetSkillAssets(nil)

	requests := []struct{ method, target string }{
		{http.MethodGet, "/api/skills/status"},
		{http.MethodGet, "/api/skills/download"},
		{http.MethodPost, "/api/skills/install"},
		{http.MethodPost, "/api/skills/install-custom"},
		{http.MethodPost, "/api/skills/custom/remove"},
		{http.MethodPost, "/api/skills/save-zip"},
		{http.MethodPost, "/api/skills/dismiss-update"},
	}
	for _, req := range requests {
		rec := serveSkills(t, srv, req.method, req.target, `{}`)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"skill_unavailable"`) {
			t.Fatalf("%s %s = %d %s", req.method, req.target, rec.Code, rec.Body.String())
		}
	}
}
