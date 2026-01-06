package env

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"gitlab.com/fiveturns/cicdclient"
)

type Env struct {
	Credentials cicdclient.Credentials

	WorkingDir string
	CacheDir   string
	StagingDir string
	Shell      string
	Timeout    time.Duration

	Env map[string]string

	Stdout io.Writer
	Stderr io.Writer

	Success bool
}

func (e *Env) Print(desc string) {
	fmt.Fprintf(e.Stdout, "\x1b[36;1m%s\x1b[0;m\n", desc)
}

func (e *Env) Lol(input any) {
	dump, _ := json.MarshalIndent(input, "", "  ")
	e.Stdout.Write(dump)
	e.Stdout.Write([]byte{'\n'})
}
