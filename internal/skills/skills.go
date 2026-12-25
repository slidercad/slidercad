// Package skills installs and packages the bundled SliderCAD modeling skill for
// AI coding agents. Callers supply the skill filesystem and the home directory.
package skills

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"time"
)

const (
	// SkillName is the folder name of the skill inside an agent's skills directory.
	SkillName = "slidercad-modeling"
	// Build123dVersion is the build123d release the bundled skill was checked against.
	Build123dVersion = "0.14.0"
	// ManifestName is the metadata file written into every installed copy.
	ManifestName = ".slidercad-skill.json"
	// ManifestSchemaVersion is the on-disk format version of ManifestName.
	ManifestSchemaVersion = 1
)

var (
	ErrModified      = errors.New("existing skill folder has local changes")
	ErrSymlink       = errors.New("refusing to write through symlink")
	ErrMissingDir    = errors.New("parent folder no longer exists")
	ErrUnknownTarget = errors.New("unknown skill target")
)

// Manifest is the content of ManifestName.
type Manifest struct {
	SchemaVersion    int    `json:"schema_version"`
	SkillName        string `json:"skill_name"`
	AppVersion       string `json:"app_version"`
	ContentHash      string `json:"content_hash"`
	Build123dVersion string `json:"build123d_version"`
	InstalledAt      string `json:"installed_at"`
}

// skillFiles lists the slash-separated paths of the files that make up a skill
// tree, in sorted order.
func skillFiles(fsys fs.FS) ([]string, error) {
	var files []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		switch d.Name() {
		case ManifestName, ".DS_Store", "Thumbs.db":
			return nil
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list skill files: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

// ContentHash returns a "sha256:<hex>" digest of a skill tree. Line endings are
// normalized so that checkouts and builds on different platforms agree.
func ContentHash(skillFS fs.FS) (string, error) {
	files, err := skillFiles(skillFS)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, rel := range files {
		data, err := fs.ReadFile(skillFS, rel)
		if err != nil {
			return "", fmt.Errorf("hash skill file %s: %w", rel, err)
		}
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(data))
		h.Write(data)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func buildManifest(skillFS fs.FS, appVersion string, now time.Time) ([]byte, error) {
	hash, err := ContentHash(skillFS)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(Manifest{
		SchemaVersion:    ManifestSchemaVersion,
		SkillName:        SkillName,
		AppVersion:       appVersion,
		ContentHash:      hash,
		Build123dVersion: Build123dVersion,
		InstalledAt:      now.UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode skill manifest: %w", err)
	}
	return append(data, '\n'), nil
}

// BuildZip packages the skill as a zip archive holding a single SkillName folder.
func BuildZip(skillFS fs.FS, appVersion string) ([]byte, error) {
	now := time.Now()
	manifest, err := buildManifest(skillFS, appVersion, now)
	if err != nil {
		return nil, err
	}
	files, err := skillFiles(skillFS)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(rel string, data []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{
			Name:     path.Join(SkillName, rel),
			Method:   zip.Deflate,
			Modified: now,
		})
		if err != nil {
			return fmt.Errorf("add %s to zip: %w", rel, err)
		}
		if _, err := w.Write(data); err != nil {
			return fmt.Errorf("write %s to zip: %w", rel, err)
		}
		return nil
	}

	for _, rel := range files {
		data, err := fs.ReadFile(skillFS, rel)
		if err != nil {
			return nil, fmt.Errorf("read skill file %s: %w", rel, err)
		}
		if err := add(rel, data); err != nil {
			return nil, err
		}
	}
	if err := add(ManifestName, manifest); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("finish skill zip: %w", err)
	}
	return buf.Bytes(), nil
}
