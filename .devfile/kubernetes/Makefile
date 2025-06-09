.ONESHELL:

build:
	export BASE_IMAGE=$$(../hack/latest_image.sh)
	sudo docker build -t registry.gitlab.com/gitlab-org/ci-cd/runner-tools/workspaces/josephburnett:kubernetes --build-arg BASE_IMAGE=$$BASE_IMAGE .

login:
	sudo docker login registry.gitlab.com -u josephburnett -p $$(cat $$GL_TOKEN_FILE_PATH)

run:
	sudo docker run -v /var/run/docker.sock:/var/run/docker.sock -it registry.gitlab.com/gitlab-org/ci-cd/runner-tools/workspaces/josephburnett:dockerfile