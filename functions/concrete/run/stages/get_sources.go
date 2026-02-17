package stages

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gitlab.com/gitlab-org/gitlab-runner/functions/concrete/run/env"
)

type GetSources struct {
	AllowGitFetch     bool
	Checkout          bool
	MaxAttempts       int
	SubmoduleStrategy string
	LFSDisabled       bool
	Depth             int
	RepoURL           string
	Refspecs          []string
	SHA               string
	ObjectFormat      string

	GitStrategy   string
	GitCloneFlags []string
	GitFetchFlags []string
	GitCleanFlags []string

	Ref string

	SubmoduleDepth       int
	SubmoduleUpdateFlags []string
	SubmodulePaths       []string

	PreCloneStep  Step
	PostCloneStep Step

	ClearWorktreeOnRetry bool

	UseNativeClone        bool
	UseBundleURIs         bool
	SafeDirectoryCheckout bool
}

func (s GetSources) Run(ctx context.Context, e *env.Env) error {
	projectDir := e.WorkingDir

	switch s.GitStrategy {
	case "none":
		e.Notice("Skipping Git repository setup")
		return os.MkdirAll(projectDir, 0o755)

	case "empty":
		e.Notice("Skipping Git repository setup and creating an empty build directory")
		if err := os.RemoveAll(projectDir); err != nil {
			return fmt.Errorf("removing project dir: %w", err)
		}
		return os.MkdirAll(projectDir, 0o755)

	case "fetch", "clone":
		// handled below

	default:
		return fmt.Errorf("unknown GIT_STRATEGY: %s", s.GitStrategy)
	}

	if err := s.PreCloneStep.Run(ctx, e); err != nil {
		return fmt.Errorf("pre_clone_script: %w", err)
	}

	if err := s.cleanupGitLocks(projectDir); err != nil {
		return fmt.Errorf("cleaning git locks: %w", err)
	}

	var err error
	for attempt := 1; attempt <= s.MaxAttempts; attempt++ {
		if attempt > 1 {
			e.Warning("Retrying git fetch (attempt %d/%d)...", attempt, s.MaxAttempts)
			if s.ClearWorktreeOnRetry && attempt == 2 {
				if clearErr := s.clearWorktree(ctx, e, projectDir); clearErr != nil {
					e.Warning("Failed to clear worktree: %v", clearErr)
				}
			}
		}

		err = s.getSourcesOnce(ctx, e, projectDir)
		if err == nil {
			break
		}
	}
	if err != nil {
		return err
	}

	if err := s.PostCloneStep.Run(ctx, e); err != nil {
		return fmt.Errorf("post_clone_script: %w", err)
	}

	return nil
}

// getSourcesOnce performs a single clone/fetch, checkout, LFS pull, and
// submodule update.
func (s GetSources) getSourcesOnce(ctx context.Context, e *env.Env, projectDir string) error {
	if s.GitStrategy == "clone" {
		if err := os.RemoveAll(projectDir); err != nil {
			return fmt.Errorf("removing project dir for clone: %w", err)
		}
	}

	if s.SafeDirectoryCheckout {
		if err := git(ctx, e, nil, "config", "--global", "--add", "safe.directory", projectDir); err != nil {
			return fmt.Errorf("adding safe.directory: %w", err)
		}
	}

	// Disable LFS smudge during fetch/clone; we explicitly pull LFS after checkout.
	gitEnv := map[string]string{}
	if !s.LFSDisabled {
		gitEnv["GIT_LFS_SKIP_SMUDGE"] = "1"
	}

	extConfigFile, cleanupConfig, err := s.setupExternalGitConfig(e)
	if err != nil {
		return fmt.Errorf("setting up git config: %w", err)
	}
	defer cleanupConfig()

	templateDir, cleanupTemplate, err := s.setupTemplateDir(e, extConfigFile)
	if err != nil {
		return fmt.Errorf("setting up template dir: %w", err)
	}
	defer cleanupTemplate()

	remoteURL := s.remoteURLWithoutCreds()

	if s.GitStrategy == "clone" && s.UseNativeClone {
		if err := s.gitClone(ctx, e, projectDir, templateDir, remoteURL, gitEnv); err != nil {
			return err
		}
	} else {
		if err := s.gitInit(ctx, e, projectDir, templateDir, remoteURL, extConfigFile, gitEnv); err != nil {
			return err
		}
		if err := s.gitFetch(ctx, e, projectDir, gitEnv); err != nil {
			return err
		}
	}

	if s.Checkout {
		if err := s.gitCheckout(ctx, e, projectDir, gitEnv); err != nil {
			return err
		}
		if err := s.gitLFSPull(ctx, e, gitEnv); err != nil {
			return err
		}
	} else {
		e.Notice("Skipping Git checkout")
	}

	return s.updateSubmodules(ctx, e, extConfigFile, gitEnv)
}

// setupExternalGitConfig writes a git config with insteadOf rules to rewrite
// the repo URL from credential-free to credential-bearing form. This keeps
// credentials out of .git/config in the build directory.
func (s GetSources) setupExternalGitConfig(e *env.Env) (string, func(), error) {
	extConfigFile := filepath.Join(e.WorkingDir, ".gitlab-runner.ext.conf")
	noop := func() {}

	parsed, err := url.Parse(s.RepoURL)
	if err != nil {
		return "", noop, fmt.Errorf("parsing repo URL: %w", err)
	}

	var lines []string

	withCreds := parsed.String()
	without := *parsed
	without.User = nil
	withoutCreds := without.String()

	if withCreds != withoutCreds {
		lines = append(lines,
			fmt.Sprintf("[url %q]", withCreds),
			fmt.Sprintf("\tinsteadOf = %s", withoutCreds),
		)
	}

	if s.UseBundleURIs {
		lines = append(lines, "[transfer]", "\tbundleURI = true")
	}

	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(extConfigFile, []byte(content), 0o600); err != nil {
		return "", noop, fmt.Errorf("writing external git config: %w", err)
	}

	return extConfigFile, func() { _ = os.Remove(extConfigFile) }, nil
}

// setupTemplateDir creates a git template directory whose config includes the
// external git config. New repos created with --template automatically pick up
// credential configuration.
func (s GetSources) setupTemplateDir(e *env.Env, extConfigFile string) (string, func(), error) {
	templateDir, err := os.MkdirTemp(e.WorkingDir, "git-template-*")
	if err != nil {
		return "", func() {}, fmt.Errorf("creating template dir: %w", err)
	}

	cleanup := func() { _ = os.RemoveAll(templateDir) }

	absExtConfig, err := filepath.Abs(extConfigFile)
	if err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("resolving ext config path: %w", err)
	}

	lines := []string{
		"[init]", "\tdefaultBranch = none",
		"[fetch]", "\trecurseSubmodules = false",
		"[credential]", "\tinteractive = never",
		"[gc]", "\tautoDetach = false",
		"[include]", fmt.Sprintf("\tpath = %s", absExtConfig),
	}

	content := strings.Join(lines, "\n") + "\n"
	templateConfig := filepath.Join(templateDir, "config")
	if err := os.WriteFile(templateConfig, []byte(content), 0o644); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("writing template config: %w", err)
	}

	return templateDir, cleanup, nil
}

func (s GetSources) remoteURLWithoutCreds() string {
	parsed, err := url.Parse(s.RepoURL)
	if err != nil {
		return s.RepoURL
	}
	parsed.User = nil
	return parsed.String()
}

func (s GetSources) gitInit(ctx context.Context, e *env.Env, projectDir, templateDir, remoteURL, extConfigFile string, extraEnv map[string]string) error {
	args := []string{"init", projectDir, "--template", templateDir}
	if s.ObjectFormat != "" && s.ObjectFormat != "sha1" {
		args = append(args, "--object-format", s.ObjectFormat)
	}

	if err := git(ctx, e, extraEnv, args...); err != nil {
		return fmt.Errorf("git init: %w", err)
	}

	if err := os.Chdir(projectDir); err != nil {
		return fmt.Errorf("chdir to project: %w", err)
	}

	if err := git(ctx, e, extraEnv, "remote", "add", "origin", remoteURL); err != nil {
		// Already exists — update it.
		if err := git(ctx, e, extraEnv, "remote", "set-url", "origin", remoteURL); err != nil {
			return fmt.Errorf("setting remote URL: %w", err)
		}

		// For existing repos the template isn't reapplied, so explicitly
		// include the external config.
		absExtConfig, _ := filepath.Abs(extConfigFile)
		pattern := regexp.QuoteMeta(filepath.Base(extConfigFile)) + "$"
		if err := git(ctx, e, extraEnv,
			"config", "--file", filepath.Join(".git", "config"),
			"--replace-all", "include.path", absExtConfig, pattern,
		); err != nil {
			return fmt.Errorf("configuring include.path for existing repo: %w", err)
		}
	} else {
		e.Notice("Created fresh repository.")
	}

	return nil
}

func (s GetSources) gitFetch(ctx context.Context, e *env.Env, projectDir string, extraEnv map[string]string) error {
	if err := os.Chdir(projectDir); err != nil {
		return fmt.Errorf("chdir to project: %w", err)
	}

	if s.Depth > 0 {
		e.Notice("Fetching changes with git depth set to %d...", s.Depth)
	} else {
		e.Notice("Fetching changes...")
	}

	fetchArgs := []string{"fetch", "origin", "--no-recurse-submodules"}
	fetchArgs = append(fetchArgs, s.Refspecs...)
	if s.Depth > 0 {
		fetchArgs = append(fetchArgs, "--depth", strconv.Itoa(s.Depth))
	}
	fetchArgs = append(fetchArgs, s.GitFetchFlags...)

	// If depth is unset and the repo is shallow, try to unshallow.
	if s.Depth <= 0 && isShallowRepo(projectDir) {
		unshallowArgs := make([]string, len(fetchArgs))
		copy(unshallowArgs, fetchArgs)
		unshallowArgs = append(unshallowArgs, "--unshallow")

		if err := git(ctx, e, extraEnv, unshallowArgs...); err == nil {
			return nil
		}
		// Fall through to normal fetch if unshallow fails.
	}

	return git(ctx, e, extraEnv, fetchArgs...)
}

func (s GetSources) gitClone(ctx context.Context, e *env.Env, projectDir, templateDir, remoteURL string, extraEnv map[string]string) error {
	switch {
	case s.Depth > 0:
		e.Notice("Cloning repository for %s with git depth set to %d...", s.Ref, s.Depth)
	case s.Ref != "":
		e.Notice("Cloning repository for %s...", s.Ref)
	default:
		e.Notice("Cloning repository...")
	}

	cloneArgs := []string{"clone", "--no-checkout", remoteURL, projectDir, "--template", templateDir}
	if s.Depth > 0 {
		cloneArgs = append(cloneArgs, "--depth", strconv.Itoa(s.Depth))
	}
	if strings.HasPrefix(s.Ref, "refs/") {
		cloneArgs = append(cloneArgs, "--revision", s.Ref)
	} else if s.Ref != "" {
		cloneArgs = append(cloneArgs, "--branch", s.Ref)
	}
	cloneArgs = append(cloneArgs, s.GitCloneFlags...)

	if err := git(ctx, e, extraEnv, cloneArgs...); err != nil {
		return fmt.Errorf("git clone: %w", err)
	}

	return os.Chdir(projectDir)
}

func (s GetSources) gitCheckout(ctx context.Context, e *env.Env, projectDir string, extraEnv map[string]string) error {
	if err := os.Chdir(projectDir); err != nil {
		return fmt.Errorf("chdir to project: %w", err)
	}

	short := s.SHA
	if len(short) > 8 {
		short = short[:8]
	}
	e.Notice("Checking out %s as detached HEAD (ref is %s)...", short, s.Ref)

	if err := git(ctx, e, extraEnv, "-c", "submodule.recurse=false", "checkout", "-f", "-q", s.SHA); err != nil {
		return fmt.Errorf("git checkout: %w", err)
	}

	if len(s.GitCleanFlags) > 0 {
		cleanArgs := append([]string{"clean"}, s.GitCleanFlags...)
		if err := git(ctx, e, extraEnv, cleanArgs...); err != nil {
			return fmt.Errorf("git clean: %w", err)
		}
	}

	return nil
}

func (s GetSources) gitLFSPull(ctx context.Context, e *env.Env, extraEnv map[string]string) error {
	if s.LFSDisabled || !hasCommand(ctx, "git", "lfs", "version") {
		return nil
	}

	e.Notice("Pulling LFS objects...")
	return git(ctx, e, extraEnv, "lfs", "pull")
}

func (s GetSources) updateSubmodules(ctx context.Context, e *env.Env, extConfigFile string, extraEnv map[string]string) error {
	switch s.SubmoduleStrategy {
	case "none", "":
		e.Notice("Skipping Git submodules setup")
		return nil
	case "normal":
		return s.doSubmoduleUpdate(ctx, e, extConfigFile, extraEnv, false)
	case "recursive":
		return s.doSubmoduleUpdate(ctx, e, extConfigFile, extraEnv, true)
	default:
		return fmt.Errorf("unknown GIT_SUBMODULE_STRATEGY: %s", s.SubmoduleStrategy)
	}
}

func (s GetSources) doSubmoduleUpdate(ctx context.Context, e *env.Env, extConfigFile string, extraEnv map[string]string, recursive bool) error {
	switch {
	case recursive && s.SubmoduleDepth > 0:
		e.Notice("Updating/initializing submodules recursively with git depth set to %d...", s.SubmoduleDepth)
	case recursive:
		e.Notice("Updating/initializing submodules recursively...")
	case s.SubmoduleDepth > 0:
		e.Notice("Updating/initializing submodules with git depth set to %d...", s.SubmoduleDepth)
	default:
		e.Notice("Updating/initializing submodules...")
	}

	if err := git(ctx, e, extraEnv, "submodule", "init"); err != nil {
		return fmt.Errorf("submodule init: %w", err)
	}

	syncArgs := []string{"submodule", "sync"}
	if recursive {
		syncArgs = append(syncArgs, "--recursive")
	}
	syncArgs = append(syncArgs, s.submodulePathArgs()...)

	if err := git(ctx, e, extraEnv, syncArgs...); err != nil {
		return fmt.Errorf("submodule sync: %w", err)
	}

	foreachArgs := []string{"submodule", "foreach"}
	if recursive {
		foreachArgs = append(foreachArgs, "--recursive")
	}

	cleanFlags := s.GitCleanFlags
	if len(cleanFlags) == 0 {
		cleanFlags = []string{"-ffdx"}
	}
	cleanCmd := "git clean " + strings.Join(cleanFlags, " ")

	_ = git(ctx, e, extraEnv, append(foreachArgs, cleanCmd)...)
	_ = git(ctx, e, extraEnv, append(foreachArgs, "git reset --hard")...)

	absExtConfig, _ := filepath.Abs(extConfigFile)
	withCreds := func(args []string) []string {
		return append([]string{"-c", "include.path=" + absExtConfig}, args...)
	}

	updateArgs := []string{"submodule", "update", "--init"}
	if recursive {
		updateArgs = append(updateArgs, "--recursive")
	}
	if s.SubmoduleDepth > 0 {
		updateArgs = append(updateArgs, "--depth", strconv.Itoa(s.SubmoduleDepth))
	}
	updateArgs = append(updateArgs, s.SubmoduleUpdateFlags...)
	updateArgs = append(updateArgs, s.submodulePathArgs()...)

	if err := git(ctx, e, extraEnv, withCreds(updateArgs)...); err != nil {
		e.Warning("Updating submodules failed. Retrying...")

		if s.hasRemoteFlag() {
			fetchCmd := "git fetch origin +refs/heads/*:refs/remotes/origin/*"
			_ = git(ctx, e, extraEnv, withCreds(append(foreachArgs, fetchCmd))...)
		}

		_ = git(ctx, e, extraEnv, syncArgs...)
		if err := git(ctx, e, extraEnv, withCreds(updateArgs)...); err != nil {
			return fmt.Errorf("submodule update (retry): %w", err)
		}
		_ = git(ctx, e, extraEnv, append(foreachArgs, "git reset --hard")...)
	} else {
		e.Notice("Updated submodules")
		_ = git(ctx, e, extraEnv, syncArgs...)
	}

	_ = git(ctx, e, extraEnv, append(foreachArgs, cleanCmd)...)

	// Configure each submodule to include the external git config so that
	// git operations inside submodule dirs authenticate properly. Always
	// recursive to preserve existing workflows even when strategy is "normal".
	e.Notice("Configuring submodules to use parent git credentials...")
	credCmd := fmt.Sprintf("git config --replace-all include.path '%s'", absExtConfig)
	_ = git(ctx, e, extraEnv, "submodule", "foreach", "--recursive", credCmd)

	if !s.LFSDisabled && hasCommand(ctx, "git", "lfs", "version") {
		e.Notice("Pulling LFS files for submodules...")
		_ = git(ctx, e, extraEnv, withCreds(append(foreachArgs, "git lfs pull"))...)
	}

	return nil
}

func (s GetSources) submodulePathArgs() []string {
	if len(s.SubmodulePaths) == 0 {
		return nil
	}
	return append([]string{"--"}, s.SubmodulePaths...)
}

func (s GetSources) hasRemoteFlag() bool {
	for _, f := range s.SubmoduleUpdateFlags {
		if strings.EqualFold(f, "--remote") {
			return true
		}
	}
	return false
}

func (s GetSources) cleanupGitLocks(projectDir string) error {
	gitDir := filepath.Join(projectDir, ".git")

	for _, f := range []string{"index.lock", "shallow.lock", "HEAD.lock", "config.lock"} {
		_ = os.Remove(filepath.Join(gitDir, f))
	}

	_ = os.Remove(filepath.Join(gitDir, "hooks", "post-checkout"))

	refsDir := filepath.Join(gitDir, "refs")
	_ = filepath.Walk(refsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && strings.HasSuffix(path, ".lock") {
			_ = os.Remove(path)
		}
		return nil
	})

	return nil
}

func (s GetSources) clearWorktree(ctx context.Context, e *env.Env, projectDir string) error {
	e.Notice("Deleting tracked and untracked files...")

	info, err := os.Stat(projectDir)
	if err != nil || !info.IsDir() {
		return nil
	}

	if err := os.Chdir(projectDir); err != nil {
		return err
	}

	if err := git(ctx, e, nil, "rm", "-rf", "--ignore-unmatch", "."); err != nil {
		return err
	}

	return git(ctx, e, nil, "clean", "-ffdx")
}

func git(ctx context.Context, e *env.Env, extraEnv map[string]string, args ...string) error {
	return e.Command(ctx, "git", extraEnv, args...)
}

func hasCommand(ctx context.Context, name string, args ...string) bool {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run() == nil
}

func isShallowRepo(projectDir string) bool {
	_, err := os.Stat(filepath.Join(projectDir, ".git", "shallow"))
	return err == nil
}
