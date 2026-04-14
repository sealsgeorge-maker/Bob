package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
	"golang.org/x/mod/module"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

type GitFetcher struct {
	cacheDir string
	options  CloneOptions
	mu       sync.Mutex
}

type CloneOptions struct {
	Depth int
}

func New(cacheDir string, options CloneOptions) *GitFetcher {
	return &GitFetcher{cacheDir: cacheDir, options: options}
}

// BuildRepoPath constructs a repository path from a Git endpoint.
// Uses string concatenation to preserve forward slashes, which is required
// for Go module paths even on Windows.
func BuildRepoPath(endpoint *transport.Endpoint) string {
	if endpoint.Path == "/" {
		return endpoint.Host
	}
	return endpoint.Host + endpoint.Path
}

func (gf *GitFetcher) Get(ctx context.Context, url, version string) (string, error) {
	gf.mu.Lock()
	defer gf.mu.Unlock()

	start := time.Now()

	cleanURL, auth, err := gf.stripCredentials(url)
	if err != nil {
		return "", fmt.Errorf("parsing git URL: %w", err)
	}

	endpoint, err := transport.NewEndpoint(cleanURL)
	if err != nil {
		return "", fmt.Errorf("parsing git endpoint: %w", err)
	}

	repoPath := BuildRepoPath(endpoint)

	repoDir, err := module.EscapePath(repoPath)
	if err != nil {
		return "", fmt.Errorf("escaping path: %w", err)
	}

	log.Debug(ctx, "resolved repository location", "repo_path", repoPath, "as_dir", repoDir)

	// 1. Check if we have cached content for this reference
	cachedSHA := gf.getCachedSHAForRef(repoDir, version)
	if cachedSHA != "" && gf.hasCachedContent(repoDir, cachedSHA) {
		log.Debug(ctx, "found cached content", "version", version, "sha", shortSHA(cachedSHA))

		// We have cached content, try to validate it against remote
		currentSHA, err := gf.getCurrentSHA(ctx, repoDir, cleanURL, auth, version)
		if err != nil {
			return "", fmt.Errorf("getting current SHA for %q: %w", version, err)
		}

		// Network worked - check if SHA changed
		if currentSHA == cachedSHA {
			log.Debug(ctx, "cache up to date", "sha", shortSHA(cachedSHA))
			stepDir := gf.getSHAPath(repoDir, cachedSHA)
			if err := gf.validateStepDir(stepDir); err != nil {
				return "", fmt.Errorf("cached content invalid: %w", err)
			}
			return stepDir, nil
		}

		log.Debug(ctx, "ref updated", "version", version, "old", shortSHA(cachedSHA), "new", shortSHA(currentSHA))

		// SHA changed - need to fetch new content
		if err := gf.storeSHAForRef(repoDir, version, currentSHA); err != nil {
			return "", fmt.Errorf("storing SHA for ref %q: %w", version, err)
		}

		// Check if we already have content for the new SHA
		if gf.hasCachedContent(repoDir, currentSHA) {
			log.Debug(ctx, "content cached for new SHA", "sha", shortSHA(currentSHA))
			stepDir := gf.getSHAPath(repoDir, currentSHA)
			if err := gf.validateStepDir(stepDir); err != nil {
				return "", fmt.Errorf("cached content invalid: %w", err)
			}
			return stepDir, nil
		}

		// Need to checkout new SHA
		return gf.checkoutSHA(ctx, repoDir, currentSHA)
	}

	log.Debug(ctx, "no cached content, fetching fresh", "version", version)

	// 2. No cached content - need to fetch fresh
	currentSHA, err := gf.getCurrentSHA(ctx, repoDir, cleanURL, auth, version)
	if err != nil {
		return "", fmt.Errorf("getting current SHA for %q: %w", version, err)
	}

	// 3. Store the reference mapping
	if err := gf.storeSHAForRef(repoDir, version, currentSHA); err != nil {
		return "", fmt.Errorf("storing SHA for ref %q: %w", version, err)
	}

	// 4. Check if we already have content for this SHA
	if gf.hasCachedContent(repoDir, currentSHA) {
		log.Debug(ctx, "content already cached", "sha", shortSHA(currentSHA))
		stepDir := gf.getSHAPath(repoDir, currentSHA)
		if err := gf.validateStepDir(stepDir); err != nil {
			return "", fmt.Errorf("cached content invalid: %w", err)
		}
		return stepDir, nil
	}

	// 5. Checkout SHA to new directory atomically
	stepDir, err := gf.checkoutSHA(ctx, repoDir, currentSHA)
	if err != nil {
		return "", err
	}

	log.Debug(ctx, "fetched step from git repository", "url", cleanURL, "version", version, "sha", shortSHA(currentSHA), "duration", time.Since(start).Round(time.Millisecond))
	return stepDir, nil
}

func (gf *GitFetcher) find(ctx context.Context, repo *git.Repository, version string) (*Reference, error) {
	if tag, err := repo.Tag(version); err == nil {
		annotatedTag, err := repo.TagObject(tag.Hash())

		// object not found is returned for lightweight tags
		if err != nil && !errors.Is(err, plumbing.ErrObjectNotFound) {
			return nil, fmt.Errorf("getting annotated tag: %w", err)
		}

		if annotatedTag != nil {
			log.Debug(ctx, "found annotated tag", "version", version, "target", shortSHA(annotatedTag.Target.String()))
			return NewReferenceToAnnotatedTag(annotatedTag), nil
		}

		log.Debug(ctx, "found lightweight tag", "version", version, "sha", shortSHA(tag.Hash().String()))
		return NewReference(tag), nil
	}

	if branch, err := repo.Reference(plumbing.NewBranchReferenceName(version), true); err == nil {
		log.Debug(ctx, "found branch", "version", version, "sha", shortSHA(branch.Hash().String()))
		return NewReference(branch), nil
	}

	if partial, err := repo.Reference(plumbing.NewBranchReferenceName("refs/heads/"+version), true); err == nil {
		log.Debug(ctx, "found branch", "version", version, "sha", shortSHA(partial.Hash().String()))
		return NewReference(partial), nil
	}

	log.Debug(ctx, "searching commits", "version", version)
	commits, err := repo.CommitObjects()
	if err != nil {
		return nil, fmt.Errorf("getting commit objects: %w", err)
	}
	defer commits.Close()

	var found *plumbing.Reference
	err = commits.ForEach(func(c *object.Commit) error {
		h := c.Hash.String()

		if h == version || (len(version) >= 4 && len(version) <= 40 && strings.HasPrefix(h, version)) {
			log.Debug(ctx, "found commit", "prefix", version, "sha", shortSHA(h))
			found = plumbing.NewHashReference(plumbing.ReferenceName(h), c.ID())
			return storer.ErrStop
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("searching commits: %w", err)
	}

	if found == nil {
		log.Debug(ctx, "version not found", "version", version)
		return nil, nil
	}

	return NewReference(found), nil
}

// updateBareRepo ensures the bare repository is up to date
func (gf *GitFetcher) updateBareRepo(ctx context.Context, repoDir, url string, auth transport.AuthMethod) error {
	gitDir := filepath.Join(gf.cacheDir, repoDir, ".git")

	if _, err := os.Stat(gitDir); err == nil {
		// Bare repo exists, fetch updates
		repo, err := gf.openBareRepo(repoDir)
		if err != nil {
			return err
		}

		if err := repo.FetchContext(ctx, &git.FetchOptions{
			Auth:  auth,
			Depth: gf.options.Depth,
		}); err != nil {
			if !errors.Is(err, git.NoErrAlreadyUpToDate) {
				return fmt.Errorf("fetching: %w", err)
			}
		}

		log.Debug(ctx, "bare repo updated", "git_dir", gitDir)
		return nil
	}

	// Bare repo doesn't exist, create it
	log.Debug(ctx, "cloning bare repo", "depth", gf.options.Depth)
	if err := os.MkdirAll(filepath.Join(gf.cacheDir, repoDir), 0o777); err != nil {
		return fmt.Errorf("creating repository directory: %w", err)
	}

	_, err := git.PlainCloneContext(ctx, gitDir, false, &git.CloneOptions{
		Depth:             gf.options.Depth,
		URL:               url,
		Auth:              auth,
		NoCheckout:        true,
		RecurseSubmodules: git.SubmoduleRescursivity(1),
		ShallowSubmodules: true,
		Mirror:            true,
	})
	if err != nil {
		return err
	}

	log.Debug(ctx, "clone completed")
	return nil
}

// resolveSHA resolves a version (branch/tag/commit) to its SHA
func (gf *GitFetcher) resolveSHA(ctx context.Context, repoDir, version string) (string, error) {
	repo, err := gf.openBareRepo(repoDir)
	if err != nil {
		return "", err
	}

	ref, err := gf.find(ctx, repo, version)
	if err != nil {
		return "", fmt.Errorf("finding version %q: %w", version, err)
	}

	if ref == nil {
		return "", fmt.Errorf("version %q not found", version)
	}

	if ref.annotatedTag != nil {
		return ref.annotatedTag.Hash.String(), nil
	}

	return ref.ref.Hash().String(), nil
}

// openBareRepo opens a bare git repository for the given repoDir
func (gf *GitFetcher) openBareRepo(repoDir string) (*git.Repository, error) {
	gitDir := filepath.Join(gf.cacheDir, repoDir, ".git")
	repo, err := git.PlainOpen(gitDir)
	if err != nil {
		return nil, fmt.Errorf("opening git repository: %w", err)
	}
	return repo, nil
}

// validateStepDir checks that a path exists and is a directory
func (gf *GitFetcher) validateStepDir(stepDir string) error {
	info, err := os.Stat(stepDir)
	if err != nil {
		return fmt.Errorf("function directory %q does not exist: %w", stepDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("function path %q is not a directory", stepDir)
	}
	return nil
}

// getSHAPath returns the cache path for a specific SHA
func (gf *GitFetcher) getSHAPath(repoDir, sha string) string {
	escapedSHA, err := module.EscapeVersion(sha)
	if err != nil {
		// Fallback to using SHA as-is if escaping fails
		escapedSHA = sha
	}
	return filepath.Join(gf.cacheDir, repoDir, escapedSHA)
}

// getCachedSHAForRef reads the cached SHA for a reference from metadata
func (gf *GitFetcher) getCachedSHAForRef(repoDir, ref string) string {
	refFile := filepath.Join(gf.cacheDir, repoDir, ".refs", ref+".sha")
	shaBytes, err := os.ReadFile(refFile)
	if err != nil {
		return "" // No cached SHA for this reference
	}
	return strings.TrimSpace(string(shaBytes))
}

// storeSHAForRef stores the SHA for a reference in cache metadata
func (gf *GitFetcher) storeSHAForRef(repoDir, ref, sha string) error {
	refDir := filepath.Join(gf.cacheDir, repoDir, ".refs")
	if err := os.MkdirAll(refDir, 0755); err != nil {
		return fmt.Errorf("creating refs directory: %w", err)
	}

	refFile := filepath.Join(refDir, ref+".sha")
	return os.WriteFile(refFile, []byte(sha), 0644)
}

// hasCachedContent checks if we have cached content for a SHA
func (gf *GitFetcher) hasCachedContent(repoDir, sha string) bool {
	stepDir := gf.getSHAPath(repoDir, sha)
	_, err := os.Stat(stepDir)
	return err == nil
}

// getCurrentSHA gets the current SHA for a version, handling network failures gracefully
func (gf *GitFetcher) getCurrentSHA(ctx context.Context, repoDir, url string, auth transport.AuthMethod, version string) (string, error) {
	gitDir := filepath.Join(gf.cacheDir, repoDir, ".git")
	if _, err := os.Stat(gitDir); err != nil {
		// No repository exists, we must clone it
		log.Debug(ctx, "no local repo, cloning")
		if err := gf.updateBareRepo(ctx, repoDir, url, auth); err != nil {
			return "", fmt.Errorf("cloning bare repository: %w", err)
		}
	} else {
		// Repository exists, try to update it
		if err := gf.updateBareRepo(ctx, repoDir, url, auth); err != nil {
			if ctx.Err() != nil {
				return "", fmt.Errorf("network timeout during repository update: %w", ctx.Err())
			}
			return "", fmt.Errorf("updating repository: %w", err)
		}
	}

	return gf.resolveSHA(ctx, repoDir, version)
}

// checkoutSHA checks out a SHA to a new directory atomically
func (gf *GitFetcher) checkoutSHA(ctx context.Context, repoDir, sha string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	repo, err := gf.openBareRepo(repoDir)
	if err != nil {
		return "", err
	}

	commitHash := plumbing.NewHash(sha)

	// Try to get as commit first
	commit, err := repo.CommitObject(commitHash)
	if err != nil {
		// If it's not a commit, it might be an annotated tag
		tagObj, tagErr := repo.TagObject(commitHash)
		if tagErr != nil {
			return "", fmt.Errorf("fetching commit object: %w (also tried as tag: %w)", err, tagErr)
		}
		commit, err = tagObj.Commit()
		if err != nil {
			return "", fmt.Errorf("getting commit from tag: %w", err)
		}
		log.Debug(ctx, "resolved tag to commit", "tag", shortSHA(sha), "commit", shortSHA(commit.Hash.String()))
	}

	tree, err := commit.Tree()
	if err != nil {
		return "", fmt.Errorf("fetching tree: %w", err)
	}

	worktreeDir, err := os.MkdirTemp(gf.cacheDir, "")
	if err != nil {
		return "", fmt.Errorf("creating temporary worktree dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(worktreeDir) }()

	fileCount := 0
	if err := tree.Files().ForEach(func(f *object.File) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		dest := filepath.Join(worktreeDir, f.Name)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}

		src, err := f.Blob.Reader() // nolint:staticcheck
		if err != nil {
			return err
		}
		defer func() { _ = src.Close() }()

		mode, err := f.Mode.ToOSFileMode()
		if err != nil {
			return err
		}

		dst, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		defer func() { _ = dst.Close() }()

		_, err = io.Copy(dst, src)
		fileCount++
		return err
	}); err != nil {
		return "", fmt.Errorf("copying tree: %w", err)
	}

	stepDir := gf.getSHAPath(repoDir, sha)
	if err := os.Rename(worktreeDir, stepDir); err != nil {
		return "", fmt.Errorf("renaming dir: %w", err)
	}

	log.Debug(ctx, "checkout complete", "sha", shortSHA(sha), "files", fileCount)
	return stepDir, nil
}

func (gf *GitFetcher) stripCredentials(rawURL string) (cleanURL string, auth transport.AuthMethod, err error) {
	endpoint, err := transport.NewEndpoint(rawURL)
	if err != nil {
		return "", nil, err
	}

	var authMethod transport.AuthMethod
	if endpoint.User != "" || endpoint.Password != "" {
		authMethod = &http.BasicAuth{
			Username: endpoint.User,
			Password: endpoint.Password,
		}
	}

	endpoint.User = ""
	endpoint.Password = ""

	return endpoint.String(), authMethod, nil
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
