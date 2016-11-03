package common

import (
	"os"
	"path"
	"runtime"
)

const repoRemoteURL = "https://gitlab.com/gitlab-org/gitlab-test.git"
const repoSHA = "6907208d755b60ebeacb2e9dfea74c92c3449a1f"
const repoBeforeSHA = "c347ca2e140aa667b968e51ed0ffe055501fe4f4"
const repoRefName = "master"

func GetSuccessfulBuild() GetBuildResponse {
	return getLocalBuildResponse("echo Hello World")
}

func GetRemoteSuccessfulBuild() GetBuildResponse {
	return getRemoteBuildResponse("echo Hello World")
}

func GetFailedBuild() GetBuildResponse {
	return getLocalBuildResponse("exit 1")
}

func GetRemoteFailedBuild() GetBuildResponse {
	return getRemoteBuildResponse("exit 1")
}

func GetLongRunningBuild() GetBuildResponse {
	return getLocalBuildResponse("sleep 3600")
}

func GetRemoteLongRunningBuild() GetBuildResponse {
	return getRemoteBuildResponse("sleep 3600")
}

func getRemoteBuildResponse(commands string) GetBuildResponse {
	return GetBuildResponse{
		Commands:  commands,
		RepoURL:   repoRemoteURL,
		Sha:       repoSHA,
		BeforeSha: repoBeforeSHA,
		RefName:   repoRefName,
	}
}

func getLocalBuildResponse(commands string) GetBuildResponse {
	return GetBuildResponse{
		Commands:  commands,
		RepoURL:   getLocalRepoURLWithRemoteFallback(),
		Sha:       repoSHA,
		BeforeSha: repoBeforeSHA,
		RefName:   repoRefName,
	}
}

func getLocalRepoURLWithRemoteFallback() string {
	_, filename, _, _ := runtime.Caller(1)
	localRepoURL := path.Clean(path.Dir(filename) + "/../tmp/gitlab-test/.git")

	_, err := os.Stat(localRepoURL)
	if err != nil {
		return repoRemoteURL
	}

	return localRepoURL
}
