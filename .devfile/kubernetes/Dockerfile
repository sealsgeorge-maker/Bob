# Set by hack/latest_image.sh from:
# https://gitlab.com/gitlab-org/gitlab/-/blob/master/ee/lib/remote_development/settings/default_devfile.yaml
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

# Install some stuff
RUN sudo apt update

# Path for Golang installs
ENV PATH="~/go/bin:${PATH}"

# Install Golang software
RUN go install github.com/magefile/mage@latest

# Default command
CMD ["bash"]