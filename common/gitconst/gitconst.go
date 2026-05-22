// Package gitconst exposes git-related constants shared between the
// runner's common package, the shells path, and the concrete execution
// path. It is a leaf package (it imports no other gitlab-runner code) so
// it can be referenced from all three without forming the
// common -> functions/concrete/builder -> functions/concrete/run -> common
// import cycle that would arise from referencing common directly.
package gitconst

// GlobalGitConfigSeedFile is the basename of the per-job seed file that
// GIT_CONFIG_GLOBAL points at when FF_GIT_URLS_WITHOUT_TOKENS is on.
// The runner writes the file in TmpProjectDir, and user-script git
// reaches the credential helper and other per-job config through the
// file's [include] chain. The constant is the single source of truth
// for the basename across every execution path: common/build.go uses
// it when injecting GIT_CONFIG_GLOBAL into the script env, and
// functions/concrete/run/runner.go uses it when writing the file.
const GlobalGitConfigSeedFile = ".glr.gconf"
