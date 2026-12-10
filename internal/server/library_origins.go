package server

import (
	"context"
	"log"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/updates"
)

// githubAPI is the part of GitHub's REST API the server uses; *remote.GitHub
// implements it, and tests substitute a stub so they never reach the network.
type githubAPI interface {
	updates.ReleaseSource
	LatestCommit(ctx context.Context, owner, repo, etag string) (remote.Commit, string, bool, error)
}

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
// this server just made into that folder.
func (s *Server) librariesFromInput(prev []config.Library, in []libraryInput) []config.Library {
	out := make([]config.Library, 0, len(in))
	for _, li := range in {
		lib := config.Library{ID: li.ID, Name: li.Name, Path: li.Path, ReadOnly: li.ReadOnly}
		lib.Origin = originFor(prev, li)
		if lib.Origin == (config.LibraryOrigin{}) {
			lib.Origin = s.takePendingOrigin(li.Path)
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

func (s *Server) takePendingOrigin(path string) config.LibraryOrigin {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	for p, origin := range s.pendingOrigins {
		if config.SamePath(p, path) {
			delete(s.pendingOrigins, p)
			return origin
		}
	}
	return config.LibraryOrigin{}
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

// downloadStarter fetches the starter library at its latest commit and returns
// the origin to record. When GitHub's API cannot name that commit it downloads
// the default branch instead and returns no origin; the library can then be
// adopted later from Manage Libraries.
func (s *Server) downloadStarter(ctx context.Context, target string, progress func(remote.DownloadProgress)) (config.LibraryOrigin, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	commit, _, _, err := s.githubClient().LatestCommit(lookupCtx, starterOwner, starterRepo, "")
	cancel()
	if err == nil {
		return libraries.Fetch(ctx, libraries.FetchOptions{
			Owner:      starterOwner,
			Repo:       starterRepo,
			Commit:     commit.SHA,
			TargetDir:  target,
			Label:      starterLabel,
			ArchiveURL: s.archiveURL,
		}, progress)
	}
	if ctx.Err() != nil {
		return config.LibraryOrigin{}, ctx.Err()
	}
	log.Printf("Starter library commit lookup failed, downloading the default branch untracked: %v", err)
	_, err = remote.DownloadArchive(ctx, remote.DownloadOptions{
		URL:       s.archiveURL(starterOwner, starterRepo, "HEAD"),
		TargetDir: target,
		Label:     starterLabel,
	}, progress)
	return config.LibraryOrigin{}, err
}
