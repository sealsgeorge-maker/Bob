# Set by hack/latest_image.sh from:
# https://gitlab.com/gitlab-org/gitlab/-/blob/master/ee/lib/remote_development/settings/default_devfile.yaml
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

# Install some stuff
RUN sudo apt update && \
    sudo apt install -y curl unzip

# Install k3s
RUN curl -sfL https://get.k3s.io > /tmp/k3s-install.sh && \
    chmod +x /tmp/k3s-install.sh && \
    INSTALL_K3S_SKIP_START=true /tmp/k3s-install.sh && \
    sudo ln -s /usr/local/bin/k3s /usr/local/bin/kubectl && \
    rm /tmp/k3s-install.sh

# Setup k3s for rootless operation (needed in workspace environment)
RUN sudo mkdir -p /etc/rancher/k3s && \
    sudo sh -c 'echo "write-kubeconfig-mode: \"0644\"" > /etc/rancher/k3s/config.yaml'

# Copy and prepare startup script
RUN sudo mkdir -p /home/gitlab-workspaces
COPY .devfile/kubernetes/start.sh /home/gitlab-workspaces/start.sh
RUN sudo chmod +x /home/user/start.sh

# Path for Golang installs
ENV PATH="~/go/bin:${PATH}"

# Install Golang software
RUN go install github.com/magefile/mage@latest

# Default command
CMD ["bash"]