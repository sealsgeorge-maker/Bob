package schema

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"

	"gitlab.com/gitlab-org/step-runner/proto"
)

const (
	builtinPrefix = "builtin://"
)

var containsExpressionRe = regexp.MustCompile(`\${{.*}}`)

func CompileShortRef(value string) (*proto.Step_Reference, error) {
	return shortReference(value).compile()
}

type shortReference string

func (sr shortReference) compile() (*proto.Step_Reference, error) {
	value := strings.TrimSpace(string(sr))

	if containsExpressionRe.MatchString(string(sr)) {
		return &proto.Step_Reference{
			Protocol: proto.StepReferenceProtocol_dynamic,
			Url:      string(sr),
		}, nil
	}

	// filepath.IsAbs returns false for Unix-style absolute paths like "/path" on Windows
	// because Windows requires drive letters (e.g., "C:\path"). We explicitly check for
	// "/" prefix to handle Unix-style absolute paths used in cross-platform tests.
	if strings.HasPrefix(value, ".") || strings.HasPrefix(value, "/") || filepath.IsAbs(value) {
		return sr.compileLocal()
	}

	if strings.HasPrefix(string(sr), builtinPrefix) {
		return sr.compileBuiltin()
	}

	if stepRef, err := sr.compileOCI(); err == nil {
		return stepRef, nil
	}
	return sr.compileGit()
}

func (sr shortReference) compileBuiltin() (*proto.Step_Reference, error) {
	functionName := strings.TrimPrefix(string(sr), builtinPrefix)

	return &proto.Step_Reference{
		Protocol: proto.StepReferenceProtocol_function,
		Path:     []string{functionName},
	}, nil
}

func (sr shortReference) compileLocal() (*proto.Step_Reference, error) {
	path, filename := pathFilename(true, string(sr))
	return &proto.Step_Reference{
		Protocol: proto.StepReferenceProtocol_local,
		Path:     path,
		Filename: filename,
	}, nil
}

func (sr shortReference) compileGit() (*proto.Step_Reference, error) {
	parts := strings.Split(string(sr), "@")
	if len(parts) < 2 {
		return nil, fmt.Errorf("expecting url@rev. got %q", sr)
	}
	rest := strings.Join(parts[0:len(parts)-1], "@")
	rev := parts[len(parts)-1]
	url, rest, _ := strings.Cut(rest, "/-/")
	url = defaultHTTPS(url)
	path, filename := pathFilename(false, rest)
	path = append([]string{"steps"}, path...)
	return &proto.Step_Reference{
		Protocol: proto.StepReferenceProtocol_git,
		Url:      url,
		Version:  rev,
		Path:     path,
		Filename: filename,
	}, nil
}

func (sr shortReference) compileOCI() (*proto.Step_Reference, error) {
	shortRef := strings.TrimSpace(string(sr))
	if shortRef == "" {
		return nil, fmt.Errorf("empty reference")
	}

	parts := strings.Fields(shortRef)
	if len(parts) > 2 {
		return nil, fmt.Errorf("expecting '[registry/]repository[:tag] [path/to/file.yml]'. got %q", sr)
	}

	ref, err := name.ParseReference(parts[0], name.WithDefaultRegistry("MISSING"), name.WithDefaultTag("latest"))
	if err != nil {
		return nil, err
	}

	// require a registry for now. We might provide a default in the future.
	if ref.Context().RegistryStr() == "MISSING" {
		return nil, fmt.Errorf("missing registry")
	}
	path, filename := parseStepFilePath(parts)

	return &proto.Step_Reference{
		Protocol:   proto.StepReferenceProtocol_oci,
		Registry:   ref.Context().RegistryStr(),
		Repository: ref.Context().RepositoryStr(),
		Tag:        ref.Identifier(),
		Path:       path,
		Filename:   filename,
	}, nil
}

func parseStepFilePath(parts []string) ([]string, string) {
	// defaults
	path := []string{}
	filename := "func.yml"

	if len(parts) < 2 {
		return path, filename
	}

	path = strings.Split(strings.TrimSpace(parts[1]), "/")
	if len(path) == 0 {
		return path, filename
	}

	// Is the last part of the path the file?
	if strings.HasSuffix(path[len(path)-1], ".yml") || strings.HasSuffix(path[len(path)-1], ".yaml") {
		filename = path[len(path)-1]
		path = path[:len(path)-1]
	}

	path = slices.DeleteFunc(path, func(value string) bool { return strings.TrimSpace(value) == "" })

	return path, filename
}

func defaultHTTPS(stepUrl string) string {
	if strings.HasPrefix(stepUrl, "http://") || strings.HasPrefix(stepUrl, "https://") {
		return stepUrl
	}
	return "https://" + stepUrl
}

func pathFilename(allowAbsolute bool, pathStr string) ([]string, string) {
	filename := "func.yml"
	if pathStr == "" {
		return nil, filename
	}

	path := strings.Split(pathStr, "/")
	lastItemIndex := len(path) - 1

	if strings.HasSuffix(path[lastItemIndex], ".yml") {
		filename = path[lastItemIndex]
		path = path[:lastItemIndex]
	}

	if allowAbsolute && len(path) > 0 && strings.HasPrefix(pathStr, "/") {
		// for absolute paths, strings.Split results in the first element of path being empty string
		path[0] = "/"
	}

	path = slices.DeleteFunc(path, func(value string) bool { return value == "" })
	return path, filename
}
