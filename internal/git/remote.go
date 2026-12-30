package git

import (
	"context"
	"strings"
	"time"
)

// PullResult is the outcome of a pull.
type PullResult struct {
	Output string
	// Changed is set when the branch moved, so files may have changed.
	Changed bool
}

// SyncResult is the outcome of a pull and then a push.
type SyncResult struct {
	Output string
	// Pulled is set when the pull moved the branch, also when the push then failed.
	Pulled bool
	// Stage is the half that failed.
	Stage SyncStage
}

// SyncStage is a half of Sync.
type SyncStage string

const (
	StagePull SyncStage = "pull"
	StagePush SyncStage = "push"
)

// Fetch asks the remote what is new, without changing any file.
func (s *Service) Fetch(ctx context.Context, library string) (ActionOutput, error) {
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return ActionOutput{}, err
	}
	defer release()
	out, err := repo.run(ctx, command{args: []string{"fetch"}, timeout: remoteTimeout})
	if err != nil {
		return ActionOutput{}, err
	}
	repo.noteFetched()
	return ActionOutput{Output: out.text}, nil
}

// Pull fetches and moves the branch forward. It refuses when that would need a merge.
func (s *Service) Pull(ctx context.Context, library string) (PullResult, error) {
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return PullResult{}, err
	}
	defer release()
	before := repo.head(ctx)
	out, err := repo.run(ctx, command{args: []string{"pull", "--ff-only"}, timeout: remoteTimeout})
	// One that ran out of time may have moved the branch already.
	result := PullResult{Changed: repo.head(context.WithoutCancel(ctx)) != before}
	if err != nil {
		return result, err
	}
	repo.noteFetched()
	result.Output = out.text
	return result, nil
}

// Push sends the branch's commits to its upstream.
func (s *Service) Push(ctx context.Context, library string) (ActionOutput, error) {
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return ActionOutput{}, err
	}
	defer release()
	out, err := repo.run(ctx, command{args: []string{"push"}, timeout: remoteTimeout})
	return ActionOutput{Output: out.text}, err
}

// Sync pulls and then pushes. A pull that fails ends it.
func (s *Service) Sync(ctx context.Context, library string) (SyncResult, error) {
	pulled, err := s.Pull(ctx, library)
	result := SyncResult{Output: pulled.Output, Pulled: pulled.Changed}
	if err != nil {
		result.Stage = StagePull
		return result, err
	}
	pushed, err := s.Push(ctx, library)
	if err != nil {
		result.Stage = StagePush
		return result, err
	}
	result.Output = strings.TrimSpace(result.Output + "\n" + pushed.Output)
	return result, nil
}

// head is the commit the branch is at, "" before the first.
func (r *repository) head(ctx context.Context) string {
	out, err := r.run(ctx, command{readsOnly: true, args: []string{"rev-parse", "--verify", "--quiet", "HEAD"}})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out.stdout)
}

func (r *repository) noteFetched() {
	r.service.mu.Lock()
	r.service.fetched[r.key()] = time.Now()
	r.service.mu.Unlock()
}
