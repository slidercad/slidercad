package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/updates"
)

// githubAPI is the part of GitHub's REST API the server uses; *remote.GitHub
// implements it, and tests substitute a stub so they never reach the network.
type githubAPI = updates.Source

// githubClient builds the GitHub client on first use, so its User-Agent
// carries the version set by SetVersion.
func (s *Server) githubClient() githubAPI {
	s.githubOnce.Do(func() {
		if s.github == nil {
			s.github = remote.NewGitHub("SliderCAD/" + s.Version())
		}
	})
	return s.github
}

// libraryInput is a library as a client submits it. It has no origin: where a
// library came from is recorded by the server when it downloads one, so a
// request can neither erase nor forge it.
type libraryInput struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	ReadOnly bool   `json:"read_only"`
}

// librariesFromInput turns submitted libraries into config entries, carrying
// each one's origin over from prev (by ID, else by folder) or from a download
// this server just made into that folder. Pending origins are only read: the
// caller forgets them once the list is saved, so a failed save can be retried.
func (s *Server) librariesFromInput(prev []config.Library, in []libraryInput) []config.Library {
	out := make([]config.Library, 0, len(in))
	for _, li := range in {
		lib := config.Library{ID: li.ID, Name: li.Name, Path: li.Path, ReadOnly: li.ReadOnly}
		lib.Origin = originFor(prev, li)
		if lib.Origin == (config.LibraryOrigin{}) {
			lib.Origin = s.pendingOrigin(li.Path)
		}
		out = append(out, lib)
	}
	return config.NormalizeLibraries(out)
}

func originFor(prev []config.Library, li libraryInput) config.LibraryOrigin {
	for _, p := range prev {
		if li.ID != "" && p.ID == li.ID {
			if config.SamePath(p.Path, li.Path) {
				return p.Origin
			}
			return config.LibraryOrigin{}
		}
	}
	for _, p := range prev {
		if config.SamePath(p.Path, li.Path) {
			return p.Origin
		}
	}
	return config.LibraryOrigin{}
}

// rememberPendingOrigin holds the origin of a folder downloaded during
// onboarding until the wizard saves its library list.
func (s *Server) rememberPendingOrigin(path string, origin config.LibraryOrigin) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for p := range s.pendingOrigins {
		if config.SamePath(p, path) {
			delete(s.pendingOrigins, p)
		}
	}
	if s.pendingOrigins == nil {
		s.pendingOrigins = make(map[string]config.LibraryOrigin)
	}
	s.pendingOrigins[config.ExpandPath(path)] = origin
}

func (s *Server) pendingOrigin(path string) config.LibraryOrigin {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for p, origin := range s.pendingOrigins {
		if config.SamePath(p, path) {
			return origin
		}
	}
	return config.LibraryOrigin{}
}

// forgetPendingOrigins drops the pending origins of folders now saved as libraries.
func (s *Server) forgetPendingOrigins(saved []config.Library) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for p := range s.pendingOrigins {
		for _, lib := range saved {
			if config.SamePath(p, lib.Path) {
				delete(s.pendingOrigins, p)
				break
			}
		}
	}
}

func (s *Server) clearPendingOrigins() {
	s.pendingMu.Lock()
	s.pendingOrigins = nil
	s.pendingMu.Unlock()
}

const (
	starterOwner = "slidercad"
	starterRepo  = "models"
	starterLabel = "SliderCAD Models"
)

// downloadStarter fetches the starter library at its latest commit into target
// and returns the origin to record. When GitHub's API cannot name that commit it
// downloads the default branch instead and returns no origin; the library can
// then be adopted later from Manage Libraries. The download is extracted beside
// target and moved into place only when it succeeds, so a failed or cancelled
// download never leaves a half-filled folder.
func (s *Server) downloadStarter(ctx context.Context, target string, progress func(remote.DownloadProgress)) (config.LibraryOrigin, error) {
	var origin config.LibraryOrigin
	err := downloadStaged(target, func(staging string) error {
		var err error
		origin, err = s.fetchStarter(ctx, staging, progress)
		return err
	})
	return origin, err
}

func (s *Server) fetchStarter(ctx context.Context, dir string, progress func(remote.DownloadProgress)) (config.LibraryOrigin, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	commit, _, _, err := s.githubClient().LatestCommit(lookupCtx, starterOwner, starterRepo, "")
	cancel()
	if err == nil {
		s.updateChecker().RecordLibraryHead(remote.SourceFor(starterOwner, starterRepo), commit)
		return libraries.Fetch(ctx, libraries.FetchOptions{
			Owner:      starterOwner,
			Repo:       starterRepo,
			Commit:     commit.SHA,
			TargetDir:  dir,
			Label:      starterLabel,
			UserAgent:  remote.UserAgent(s.Version()),
			ArchiveURL: s.archiveURL,
		}, progress)
	}
	if ctx.Err() != nil {
		return config.LibraryOrigin{}, ctx.Err()
	}
	log.Printf("Starter library commit lookup failed, downloading the default branch untracked: %v", err)
	archiveURL := s.archiveURL
	if archiveURL == nil {
		archiveURL = remote.ArchiveURL
	}
	_, err = remote.DownloadArchive(ctx, remote.DownloadOptions{
		URL:       archiveURL(starterOwner, starterRepo, "HEAD"),
		TargetDir: dir,
		Label:     starterLabel,
		UserAgent: remote.UserAgent(s.Version()),
		// A custom archiveURL exists only so tests can serve archives locally.
		AllowLoopback: s.archiveURL != nil,
	}, progress)
	return config.LibraryOrigin{}, err
}

// downloadStaged runs fill on a fresh folder beside target and renames it to
// target when fill succeeds. target must not exist or be an empty folder.
func downloadStaged(target string, fill func(staging string) error) error {
	if entries, err := os.ReadDir(target); err == nil {
		if len(entries) > 0 {
			return fmt.Errorf("target directory is not empty: %s", target)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check target directory: %w", err)
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}
	staging, err := os.MkdirTemp(parent, ".slidercad-download-")
	if err != nil {
		return fmt.Errorf("create staging folder: %w", err)
	}
	defer os.RemoveAll(staging) // gone after the rename; cleans up otherwise

	if err := fill(staging); err != nil {
		return err
	}
	// Renaming onto an existing folder fails on Windows; Remove only takes an empty one.
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("replace empty target directory: %w", err)
	}
	if err := fsutil.RenameWithRetry(staging, target); err != nil {
		return fmt.Errorf("move download into place: %w", err)
	}
	return nil
}
