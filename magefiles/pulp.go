//go:build mage

package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/magefile/mage/mg"
	"gitlab.com/gitlab-org/gitlab-runner/magefiles/pulp"
)

func firstEnv(envs ...string) (string, string, bool) {
	for _, env := range envs {
		if val, ok := os.LookupEnv(env); ok {
			return env, val, true
		}
	}
	return "", "", false
}

type Pulp mg.Namespace

// SupportedOSVersions prints the list of OS/versions for which runner packages will be released (for the given package type and release branch)
func (p Pulp) SupportedOSVersions(dist, branch string) error {
	tokenType, tokenValue, ok := firstEnv("CI_JOB_TOKEN", "PRIVATE_TOKEN")
	if !ok {
		return errors.New("required 'CI_JOB_TOKEN' or 'PRIVATE_TOKEN' variable missing")
	}
	tokenType = strings.ReplaceAll(tokenType, "_", "-")

	os, err := pulp.Releases(dist, branch, tokenType, tokenValue)
	if err != nil {
		return err
	}
	fmt.Println(strings.Join(os, "\n"))
	return nil
}
