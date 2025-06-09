# Set by hack/latest_image.sh from:
# https://gitlab.com/gitlab-org/gitlab/-/blob/master/ee/lib/remote_development/settings/default_devfile.yaml
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

USER gitlab-workspaces
RUN sudo gpasswd -a gitlab-workspaces docker

# Install some stuff
RUN sudo apt update && \
    sudo apt install -y curl unzip

# Copy and prepare startup script
RUN mkdir -p /home/gitlab-workspaces
COPY start.sh /home/gitlab-workspaces/start.sh
RUN sudo chmod +x /home/gitlab-workspaces/start.sh

# Path for Golang installs
RUN mkdir -p /home/gitlab-workspaces/go/bin
ENV PATH="/home/gitlab-workspaces/go/bin:${PATH}"

# Install kind
RUN go install sigs.k8s.io/kind@v0.29.0

# Install Golang software
RUN go install github.com/magefile/mage@latest

# Default command
CMD ["bash"]