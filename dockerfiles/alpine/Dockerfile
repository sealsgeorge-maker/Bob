FROM alpine

RUN adduser -D -S -h /home/gitlab-runner gitlab-runner

ADD https://github.com/Yelp/dumb-init/releases/download/v1.0.2/dumb-init_1.0.2_amd64 /usr/bin/dumb-init
RUN chmod +x /usr/bin/dumb-init && \
    echo "a8defac40aaca2ca0896c7c5adbc241af60c7c3df470c1a4c469a860bd805429  /usr/bin/dumb-init" | sha256sum -c

RUN apk add --update \
		bash \
		ca-certificates \
		git \
		openssl \
		wget

COPY gitlab-ci-multi-runner-linux-amd64 /usr/bin/gitlab-ci-multi-runner
RUN chmod +x /usr/bin/gitlab-ci-multi-runner && \
	ln -s /usr/bin/gitlab-ci-multi-runner /usr/bin/gitlab-runner && \
	wget -q https://github.com/docker/machine/releases/download/v0.12.2/docker-machine-Linux-x86_64 -O /usr/bin/docker-machine && \
	chmod +x /usr/bin/docker-machine && \
        echo "3c0a1a03653dff205f27bb178773f3c294319435a2589cf3cb4456423f8cef08  /usr/bin/docker-machine" | sha256sum -c && \
	mkdir -p /etc/gitlab-runner/certs && \
	chmod -R 700 /etc/gitlab-runner

COPY entrypoint /
RUN chmod +x /entrypoint

VOLUME ["/etc/gitlab-runner", "/home/gitlab-runner"]
ENTRYPOINT ["/usr/bin/dumb-init", "/entrypoint"]
CMD ["run", "--user=gitlab-runner", "--working-directory=/home/gitlab-runner"]
