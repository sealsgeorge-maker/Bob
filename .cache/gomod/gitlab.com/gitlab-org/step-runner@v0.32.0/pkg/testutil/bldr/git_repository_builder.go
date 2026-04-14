package bldr

import (
	"regexp"
	"testing"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/stretchr/testify/require"
)

var intTestExcludePatterns []*regexp.Regexp

func init() {
	// Exclude binary executables that slow down tests
	intTestExcludePatterns = []*regexp.Regexp{
		regexp.MustCompile(`steps/.*/run$`),
		regexp.MustCompile(`steps/.*/run\.exe$`),
	}
}

type GitRepositoryBuilder struct {
	initWithFilesFromPath string
	initWithFilesExclude  []*regexp.Regexp
}

func GitRepository() *GitRepositoryBuilder {
	return &GitRepositoryBuilder{
		initWithFilesFromPath: "",
	}
}

func (bldr *GitRepositoryBuilder) InitFromIntegTestDir() *GitRepositoryBuilder {
	bldr.initWithFilesFromPath = "../../../integration_test"
	bldr.initWithFilesExclude = intTestExcludePatterns
	return bldr
}

func (bldr *GitRepositoryBuilder) Build(t *testing.T) (*git.Repository, *git.Worktree) {
	repo, err := git.InitWithOptions(memory.NewStorage(), memfs.New(), git.InitOptions{DefaultBranch: plumbing.Main})
	require.NoError(t, err)

	worktree, err := repo.Worktree()
	require.NoError(t, err)

	GitWorktree(t, worktree).
		CreateFile("README.md", "Git repository").
		Stage("README.md").
		Commit("Initial commit")

	if bldr.initWithFilesFromPath != "" {
		GitWorktree(t, worktree).
			CopyFromDir(bldr.initWithFilesFromPath, bldr.initWithFilesExclude).
			Stage(".").
			Commit("Seed initial files")
	}

	return repo, worktree
}
