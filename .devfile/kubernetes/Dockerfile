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

# Create startup script to run Docker daemon in background in home directory
RUN mkdir -p ~/bin && \
    echo '#!/bin/bash' > ~/bin/entrypoint.sh && \
    echo 'sudo dockerd &' >> ~/bin/entrypoint.sh && \
    echo 'exec "$@"' >> ~/bin/entrypoint.sh && \
    chmod +x ~/bin/entrypoint.sh

# Set the entrypoint script - use absolute path that will be expanded at runtime
ENTRYPOINT ["/bin/bash", "-c", "~/bin/entrypoint.sh"]
CMD ["bash"]