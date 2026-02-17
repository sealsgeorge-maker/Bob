package cacheprovider

type Descriptor struct {
	URL        string
	Env        map[string]string
	Headers    map[string][]string
	GoCloudURL bool
}
