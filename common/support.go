package common

import (
	"bytes"
	"io/ioutil"
	"os/exec"
	"path"
	"strings"
	"text/template"
)

const repoURL = "https://gitlab.com/gitlab-org/gitlab-test.git"
const repoSHA = "6907208d755b60ebeacb2e9dfea74c92c3449a1f"
const repoBeforeSHA = "c347ca2e140aa667b968e51ed0ffe055501fe4f4"
const repoRefName = "master"

var createRepositoryScriptTpl = `set -e
git config --global user.email || git config --global user.email "test.user@example.com"
git config --global user.name || git config --global user.name "Test User"
cd {{.Dir}}
git init
echo "a" > test
git add .
git commit -m "First commit"
echo "b" > test
git add .
git commit -m "Second commit"
echo "c" > test
git add .
git commit -m "Third commit"`

var getRepoSHAScriptTpl = `set -e
cd {{.Dir}}
git log --pretty=%H | head -n 1
`

var getRepoBeforeSHAScriptTpl = `set -e
cd {{.Dir}}
git log --pretty=%H | head -n 2 | tail -n 1
`

var getRepoRefNameScriptTpl = `set -e
cd {{.Dir}}
git status | head -n 1 | sed 's|On branch ||i'
`

func getScript(scriptTemplate string, data interface{}) (string, error) {
	template, err := template.New("scriptTemplate").Parse(scriptTemplate)
	if err != nil {
		return "", err
	}

	scriptBuffer := &bytes.Buffer{}
	err = template.Execute(scriptBuffer, data)
	if err != nil {
		return "", err
	}

	return scriptBuffer.String(), nil
}

func executeScript(scriptTemplate string, data interface{}) (string, error) {
	script, err := getScript(scriptTemplate, data)
	if err != nil {
		return "", err
	}

	tmpScriptFile, err := ioutil.TempFile("", "test_repo_script")
	if err != nil {
		return "", err
	}

	tmpScriptFile.WriteString(script)
	tmpScriptFile.Close()

	cmd := exec.Command("bash", tmpScriptFile.Name())
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(string(output)), nil
}

type temporaryRepository struct {
	Dir string

	URL           string
	RepoSHA       string
	RepoBeforeSHA string
	RepoRefName   string
}

func (tr *temporaryRepository) initialize() error {
	var err error
	var output string

	tr.Dir, err = ioutil.TempDir("", "test_repository_")
	if err != nil {
		return err
	}

	tr.URL = path.Join(tr.Dir, ".git")

	_, err = executeScript(createRepositoryScriptTpl, tr)
	if err != nil {
		return err
	}

	output, err = executeScript(getRepoSHAScriptTpl, tr)
	if err != nil {
		return err
	}
	tr.RepoSHA = output

	output, err = executeScript(getRepoBeforeSHAScriptTpl, tr)
	if err != nil {
		return err
	}
	tr.RepoBeforeSHA = output

	output, err = executeScript(getRepoRefNameScriptTpl, tr)
	if err != nil {
		return err
	}
	tr.RepoRefName = output

	return nil
}

var tmpRepository *temporaryRepository

func getTmpRepository() (*temporaryRepository, error) {
	if tmpRepository == nil {
		tmpRepository = &temporaryRepository{}
		err := tmpRepository.initialize()
		if err != nil {
			return nil, err
		}
	}

	return tmpRepository, nil
}

func getBuildResponse(commands, repoURL, sha, beforeSha, refName string) GetBuildResponse {
	return GetBuildResponse{
		RepoURL:   repoURL,
		Commands:  commands,
		Sha:       sha,
		BeforeSha: beforeSha,
		RefName:   refName,
	}
}

func getLocalBuildResponse(commands string) (GetBuildResponse, error) {
	tmpRepo, err := getTmpRepository()
	if err != nil {
		return GetBuildResponse{}, err
	}

	return getBuildResponse(commands, tmpRepo.URL, tmpRepo.RepoSHA, tmpRepo.RepoBeforeSHA, tmpRepo.RepoRefName), nil
}

func getRemoteBuildResponse(commands string) GetBuildResponse {
	return getBuildResponse(commands, repoURL, repoSHA, repoBeforeSHA, repoRefName)
}

func GetSuccessfulBuild() (GetBuildResponse, error) {
	return getLocalBuildResponse("echo Hello World")
}

func GetRemoteSuccessfulBuild() (GetBuildResponse, error) {
	return getRemoteBuildResponse("echo Hello World"), nil
}

func GetFailedBuild() (GetBuildResponse, error) {
	return getLocalBuildResponse("exit 1")
}

func GetRemoteFailedBuild() (GetBuildResponse, error) {
	return getRemoteBuildResponse("exit 1"), nil
}

func GetLongRunningBuild() (GetBuildResponse, error) {
	return getLocalBuildResponse("sleep 3600")
}

func GetRemoteLongRunningBuild() (GetBuildResponse, error) {
	return getRemoteBuildResponse("sleep 3600"), nil
}
