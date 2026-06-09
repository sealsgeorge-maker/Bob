package schema

// OCIReference is a reference to a step in an OCI image that is hosted in an OCI repository.
type OCIReference struct {
	Registry   string  `yaml:"registry"`
	Repository string  `yaml:"repository"`
	Tag        string  `yaml:"tag"`
	Dir        *string `yaml:"dir,omitempty"`
	File       *string `yaml:"file,omitempty"`
}
