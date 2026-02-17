package stages

type Cleanup struct {
	GitStrategy       string   `json:"git_strategy,omitempty"`
	SubmoduleStrategy string   `json:"submodule_strategy,omitempty"`
	GitCleanFlags     []string `json:"git_clean_flags,omitempty"`
	EnableJobCleanup  bool     `json:"enable_job_cleanup,omitempty"`
	CleanGitConfig    bool     `json:"clean_git_config,omitempty"`
}
