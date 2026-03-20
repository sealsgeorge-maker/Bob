package labels

type Labels []Label

func (l Labels) Map() map[string]string {
	m := make(map[string]string, len(l))
	for _, label := range l {
		m[label.Key] = label.Value
	}

	return m
}

type Label struct {
	Key   string
	Value string
}

func NewLabel(key string, value string) Label {
	return Label{
		Key:   key,
		Value: value,
	}
}

func RunnerLabelKey(namespace string, key string) string {
	k := runnerLabelNamespace + "/" + key
	if namespace == "" {
		return k
	}

	return namespace + "." + k
}
