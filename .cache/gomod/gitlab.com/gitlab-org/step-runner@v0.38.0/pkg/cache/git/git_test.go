package git_test

import (
	"path"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/module"

	gitFetch "gitlab.com/gitlab-org/step-runner/pkg/cache/git"
	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"
)

func TestGitFetcher(t *testing.T) {
	tests := map[string]struct {
		version          string
		path             []string
		expectClonedFile string
		modifyRepo       func(t *testing.T, repo *git.Repository) string
	}{
		"clone using the default branch": {
			version:          "main",
			expectClonedFile: "func.yml",
			path:             []string{"steps", "echo"},
			modifyRepo:       func(t *testing.T, repo *git.Repository) string { return "" },
		},
		"clone using a branch": {
			version:          "my-branch",
			expectClonedFile: "func.yml",
			path:             []string{"steps", "echo"},
			modifyRepo: func(t *testing.T, repo *git.Repository) string {
				head, err := repo.Head()
				require.NoError(t, err)

				branch := plumbing.NewHashReference("refs/heads/my-branch", head.Hash())
				err = repo.Storer.SetReference(branch)
				require.NoError(t, err)
				return ""
			},
		},
		"clone using a branch with forward slash": {
			version:          "feature/my-branch",
			expectClonedFile: "func.yml",
			path:             []string{"steps", "echo"},
			modifyRepo: func(t *testing.T, repo *git.Repository) string {
				head, err := repo.Head()
				require.NoError(t, err)

				branch := plumbing.NewHashReference("refs/heads/feature/my-branch", head.Hash())
				err = repo.Storer.SetReference(branch)
				require.NoError(t, err)
				return ""
			},
		},
		"clone using a commit hash": {
			version:          "<use commit hash returned from modifyRepo>",
			expectClonedFile: "file.txt",
			path:             []string{"steps", "echo"},
			modifyRepo: func(t *testing.T, repo *git.Repository) string {
				worktree, err := repo.Worktree()
				require.NoError(t, err)

				return bldr.GitWorktree(t, worktree).
					CreateFile(path.Join("steps", "echo", "file.txt"), "data").
					Stage(path.Join("steps", "echo", "file.txt")).
					Commit("Add text file")
			},
		},
		"clone using first eight-letters of commit hash": {
			version:          "<use commit hash returned from modifyRepo>",
			expectClonedFile: "file.txt",
			path:             []string{"steps", "echo"},
			modifyRepo: func(t *testing.T, repo *git.Repository) string {
				worktree, err := repo.Worktree()
				require.NoError(t, err)

				commit := bldr.GitWorktree(t, worktree).
					CreateFile(path.Join("steps", "echo", "file.txt"), "data").
					Stage(path.Join("steps", "echo", "file.txt")).
					Commit("Add text file")
				return commit[:8]
			},
		},
		"clone using a lightweight tag": {
			version:          "v1.0.0",
			expectClonedFile: "func.yml",
			path:             []string{"steps", "echo"},
			modifyRepo: func(t *testing.T, repo *git.Repository) string {
				head, err := repo.Head()
				require.NoError(t, err)

				_, err = repo.CreateTag("v1.0.0", head.Hash(), nil)
				require.NoError(t, err)
				return ""
			},
		},
		"clone using an annotated tag": {
			version:          "v1.0.0",
			expectClonedFile: "func.yml",
			path:             []string{"steps", "echo"},
			modifyRepo: func(t *testing.T, repo *git.Repository) string {
				head, err := repo.Head()
				require.NoError(t, err)

				opts := &git.CreateTagOptions{
					Message: "tag msg",
					Tagger: &object.Signature{
						Name:  "Sally Seashells",
						Email: "sally-seashells@gitlab+fake.com",
						When:  time.Now(),
					},
				}
				_, err = repo.CreateTag("v1.0.0", head.Hash(), opts)
				require.NoError(t, err)
				return ""
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			repo, _ := bldr.GitRepository().InitFromIntegTestDir().Build(t)
			gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)

			hash := test.modifyRepo(t, repo)
			version := test.version

			if hash != "" {
				version = hash
			}

			fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})
			clonedDir, err := fetcher.Get(t.Context(), gitServerURL, version)
			require.NoError(t, err)
			require.FileExists(t, path.Join(clonedDir, path.Join(test.path...), test.expectClonedFile))
		})
	}
}

func TestGitFetcher_Caching(t *testing.T) {
	t.Run("clone repository that has been cloned before", func(t *testing.T) {
		repo, _ := bldr.GitRepository().InitFromIntegTestDir().Build(t)

		head, err := repo.Head()
		require.NoError(t, err)

		_, err = repo.CreateTag("main-copy", head.Hash(), nil)
		require.NoError(t, err)

		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		for _, version := range []string{"main", "main-copy"} {
			clonedDir, err := fetcher.Get(t.Context(), gitServerURL, version)
			require.NoError(t, err)
			require.FileExists(t, path.Join(clonedDir, "steps/echo/func.yml"))
		}
	})

	t.Run("fetch when previously cloned repository is missing version", func(t *testing.T) {
		repo, worktree := bldr.GitRepository().InitFromIntegTestDir().Build(t)
		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		_, err := fetcher.Get(t.Context(), gitServerURL, "main")
		require.NoError(t, err)

		bldr.GitWorktree(t, worktree).
			CreateFile("file.txt", "data").
			Stage("file.txt").
			Commit("Add text file")

		head, err := repo.Head()
		require.NoError(t, err)

		_, err = repo.CreateTag("v1.0.0", head.Hash(), nil)
		require.NoError(t, err)

		clonedDir, err := fetcher.Get(t.Context(), gitServerURL, "v1.0.0")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir, "file.txt"))
	})

	t.Run("uses fresh credentials when fetching previously cloned repo", func(t *testing.T) {
		var expectPwd = "old_token"

		authUser := func(username, password string) bool {
			return username == "gitlab-ci-token" && password == expectPwd
		}

		repo, worktree := bldr.GitRepository().InitFromIntegTestDir().Build(t)
		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo, bldr.WithGitBasicAuth(authUser))
		cacheDir := t.TempDir()
		fetcher := gitFetch.New(cacheDir, gitFetch.CloneOptions{Depth: 0})

		endpoint, err := transport.NewEndpoint(gitServerURL)
		require.NoError(t, err)
		endpoint.User = "gitlab-ci-token"

		// Fetch with "old" credentials
		expectPwd = "old_token"
		endpoint.Password = expectPwd
		clonedDir1, err := fetcher.Get(t.Context(), endpoint.String(), "main")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir1, "steps/echo/func.yml"))
		require.NoFileExists(t, path.Join(clonedDir1, "new-file.txt"))

		// Add a new commit
		bldr.GitWorktree(t, worktree).
			CreateFile("new-file.txt", "data").
			Stage("new-file.txt").
			Commit("Add new file")

		// Second fetch with "new" credentials
		expectPwd = "new_token"
		endpoint.Password = expectPwd
		clonedDir2, err := fetcher.Get(t.Context(), endpoint.String(), "main")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir2, "new-file.txt"))
	})
}

func TestGitFetcher_CacheValidation(t *testing.T) {
	t.Run("cache hit when remote SHA matches cached SHA", func(t *testing.T) {
		repo, _ := bldr.GitRepository().InitFromIntegTestDir().Build(t)
		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		// First fetch - should cache
		clonedDir1, err := fetcher.Get(t.Context(), gitServerURL, "main")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir1, "steps/echo/func.yml"))

		// Second fetch - should use cache (same SHA)
		clonedDir2, err := fetcher.Get(t.Context(), gitServerURL, "main")
		require.NoError(t, err)
		require.Equal(t, clonedDir1, clonedDir2, "Should return same cached directory")
	})

	t.Run("cache hit with forward slash in branch name", func(t *testing.T) {
		repo, _ := bldr.GitRepository().InitFromIntegTestDir().Build(t)

		head, err := repo.Head()
		require.NoError(t, err)

		branch := plumbing.NewHashReference("refs/heads/feature/my-branch", head.Hash())
		err = repo.Storer.SetReference(branch)
		require.NoError(t, err)

		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		// First fetch - stores SHA under .refs/feature/my-branch.sha
		clonedDir1, err := fetcher.Get(t.Context(), gitServerURL, "feature/my-branch")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir1, "steps/echo/func.yml"))

		// Second fetch - reads cached SHA back from the nested .refs path
		clonedDir2, err := fetcher.Get(t.Context(), gitServerURL, "feature/my-branch")
		require.NoError(t, err)
		require.Equal(t, clonedDir1, clonedDir2, "Should return same cached directory")
	})

	t.Run("cache miss when remote SHA differs from cached SHA", func(t *testing.T) {
		// Create a repository that we can modify
		repo, worktree := bldr.GitRepository().InitFromIntegTestDir().Build(t)
		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		// First fetch - should cache
		clonedDir1, err := fetcher.Get(t.Context(), gitServerURL, "main")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir1, "steps/echo/func.yml"))
		require.NoFileExists(t, path.Join(clonedDir1, "new-file.txt"))

		// Update the repository by adding a new commit to main
		bldr.GitWorktree(t, worktree).
			CreateFile("new-file.txt", "new content").
			Stage("new-file.txt").
			Commit("Add new file")

		// Second fetch - should detect change and fetch fresh
		clonedDir2, err := fetcher.Get(t.Context(), gitServerURL, "main")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir2, "steps/echo/func.yml"))
		require.FileExists(t, path.Join(clonedDir2, "new-file.txt"), "Should have new file from updated repository")
		require.NotEqual(t, clonedDir1, clonedDir2, "Should return different directory after update")
	})

	t.Run("tag movement detection", func(t *testing.T) {
		// Create a repository that we can modify
		repo, worktree := bldr.GitRepository().InitFromIntegTestDir().Build(t)

		// Create initial tag pointing to current HEAD
		head, err := repo.Head()
		require.NoError(t, err)
		_, err = repo.CreateTag("latest", head.Hash(), nil)
		require.NoError(t, err)

		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		// First fetch using tag
		clonedDir1, err := fetcher.Get(t.Context(), gitServerURL, "latest")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir1, "steps/echo/func.yml"))
		require.NoFileExists(t, path.Join(clonedDir1, "tagged-file.txt"))

		// Create new commit
		newCommit := bldr.GitWorktree(t, worktree).
			CreateFile("tagged-file.txt", "tagged content").
			Stage("tagged-file.txt").
			Commit("Add tagged file")

		// Move the tag to the new commit
		err = repo.DeleteTag("latest")
		require.NoError(t, err)
		newCommitObj, err := repo.CommitObject(plumbing.NewHash(newCommit))
		require.NoError(t, err)
		_, err = repo.CreateTag("latest", newCommitObj.Hash, nil)
		require.NoError(t, err)

		// Second fetch - should detect tag movement and fetch fresh
		clonedDir2, err := fetcher.Get(t.Context(), gitServerURL, "latest")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir2, "steps/echo/func.yml"))
		require.FileExists(t, path.Join(clonedDir2, "tagged-file.txt"), "Should have new file from moved tag")
		require.NotEqual(t, clonedDir1, clonedDir2, "Should return different directory after tag movement")
	})

	t.Run("no cache available - fresh fetch", func(t *testing.T) {
		repo, _ := bldr.GitRepository().InitFromIntegTestDir().Build(t)
		gitServerURL := bldr.StartGitSmartHTTPServer(t, repo)
		fetcher := gitFetch.New(t.TempDir(), gitFetch.CloneOptions{Depth: 0})

		// First fetch with no existing cache
		clonedDir, err := fetcher.Get(t.Context(), gitServerURL, "main")
		require.NoError(t, err)
		require.FileExists(t, path.Join(clonedDir, "steps/echo/func.yml"))
	})
}

// TestBuildRepoPath verifies that BuildRepoPath constructs module paths using
// forward slashes on all platforms, including Windows. This is required because
// Go module paths must always use forward slashes.
func TestBuildRepoPath(t *testing.T) {
	testCases := []struct {
		name string
		url  string
	}{
		{
			name: "gitlab nested path",
			url:  "https://gitlab.com/josephburnett/hello-pwsh-steps",
		},
		{
			name: "github nested path",
			url:  "https://github.com/user/repo",
		},
		{
			name: "deep nesting",
			url:  "https://gitlab.com/group/subgroup/project",
		},
		{
			name: "very deep nesting",
			url:  "https://gitlab.com/a/b/c/d/e",
		},
		{
			name: "host only with trailing slash",
			url:  "https://example.com/",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			endpoint, err := transport.NewEndpoint(tc.url)
			require.NoError(t, err)

			repoPath := gitFetch.BuildRepoPath(endpoint)

			require.NotContains(t, repoPath, "\\",
				"Module path must not contain backslashes (got %q)", repoPath)

			_, err = module.EscapePath(repoPath)
			require.NoError(t, err,
				"module.EscapePath must succeed for path %q", repoPath)
		})
	}
}
