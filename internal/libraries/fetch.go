package libraries

import (
	"context"
	"errors"
	"fmt"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/remote"
)

// ArchiveURLFunc builds the zip URL for a repository at a commit or ref.
// remote.ArchiveURL outside tests.
type ArchiveURLFunc func(owner, repo, ref string) string

// FetchOptions names one exact commit of a GitHub repository to download.
type FetchOptions struct {
	Owner, Repo string
	// Commit must be a full SHA: a library is only ever installed at a known commit.
	Commit    string
	TargetDir string
	Label     string
	// UserAgent is sent with the download; it defaults to "SliderCAD".
	UserAgent string
	// ArchiveURL defaults to remote.ArchiveURL. A custom builder also lets the
	// download reach a loopback server, which is what tests need.
	ArchiveURL ArchiveURLFunc
}

// Fetch downloads a repository at an exact commit into an empty or missing
// folder and returns the origin record for it.
func Fetch(ctx context.Context, opts FetchOptions, onProgress func(remote.DownloadProgress)) (config.LibraryOrigin, error) {
	if !remote.ValidCommitSHA(opts.Commit) {
		return config.LibraryOrigin{}, errors.New("a full commit ID is required")
	}
	archiveURL := opts.ArchiveURL
	if archiveURL == nil {
		archiveURL = remote.ArchiveURL
	}
	if _, err := remote.DownloadArchive(ctx, remote.DownloadOptions{
		URL:       archiveURL(opts.Owner, opts.Repo, opts.Commit),
		TargetDir: opts.TargetDir,
		Label:     opts.Label,
		UserAgent: opts.UserAgent,
		// A custom ArchiveURL exists only so tests can serve archives locally.
		AllowLoopback: opts.ArchiveURL != nil,
	}, onProgress); err != nil {
		return config.LibraryOrigin{}, err
	}
	hash, err := TreeHash(opts.TargetDir)
	if err != nil {
		return config.LibraryOrigin{}, fmt.Errorf("record downloaded library: %w", err)
	}
	return config.LibraryOrigin{
		Source:   remote.SourceFor(opts.Owner, opts.Repo),
		Commit:   opts.Commit,
		TreeHash: hash,
	}, nil
}
