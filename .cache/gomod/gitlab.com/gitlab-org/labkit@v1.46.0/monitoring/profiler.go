package monitoring

// ProfilerEnvKey holds the environment variable name for configuring the continuous profiler.
const ProfilerEnvKey = "GITLAB_CONTINUOUS_PROFILING"

// A generic profiler config holder. Avoid
// adding driver-specific data.
type profilerOpts struct {
	ServiceVersion  string
	CredentialsFile string
}
