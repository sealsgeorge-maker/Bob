package schema

// GitReference is a reference to a step in a Git repository containing the full
// set of configuration options.
type GitReference struct {
	Dir  *string `yaml:"dir,omitempty"`
	Rev  string  `yaml:"rev"`
	Url  string  `yaml:"url"`
	File *string `yaml:"file,omitempty"`
}

func NewGitReference(url, rev string, options ...func(*GitReference)) *GitReference {
	gitReference := &GitReference{
		Url: url,
		Rev: rev,
	}

	for _, opt := range options {
		opt(gitReference)
	}

	return gitReference
}

func GitRefDir(dir string) func(*GitReference) {
	return func(j *GitReference) {
		j.Dir = &dir
	}
}
