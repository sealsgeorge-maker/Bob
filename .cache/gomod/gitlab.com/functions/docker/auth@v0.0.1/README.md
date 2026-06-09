# docker-auth

A GitLab Function that configures Docker authentication for CI/CD pipelines. It generates a `DOCKER_AUTH_CONFIG` that can be used to authenticate with container registries.

## Features

- **Username/Password Authentication**: Authenticate to any container registry using credentials
- **Credential Helper Support**: Configure Docker credential helpers for specific registries
- **Credential Store Support**: Set a default credential store for all registries
- **Preserves Existing Config**: Merges with existing `~/.docker/config.json` if present

## Usage

Add the function as a step in your `.gitlab-ci.yml`:

```yaml
my-job:
  run:
    - name: docker_auth
      step: registry.gitlab.com/functions/docker/auth:1
      inputs:
        registry: ${{ vars.CI_REGISTRY }}
        username: ${{ vars.CI_REGISTRY_USER }}
        password: ${{ vars.CI_REGISTRY_PASSWORD }}
```

## Inputs

| Input | Type | Required | Description |
|-------|------|----------|-------------|
| `registry` | string | Yes* | Registry URL (e.g., `registry.gitlab.com`) |
| `username` | string | No | Username for authentication |
| `password` | string | No | Password for authentication |
| `helper_name` | string | No | Credential helper name (e.g., `ecr-login`, `gcr`) |
| `store_name` | string | No | Default credential store name |
| `config_file` | string | No | Path to existing config.json (default: `~/.docker/config.json`) |

*Required when using `username` or `helper_name`

**Note**: You must provide exactly one of: `username`, `helper_name`, or `store_name`.

## Outputs

| Output | Type | Description |
|--------|------|-------------|
| `auth` | struct | Contains `DOCKER_AUTH_CONFIG` with the generated Docker configuration |

## Examples

### Authenticate to GitLab Container Registry

```yaml
build-image:
  run:
    - name: docker_auth
      step: registry.gitlab.com/functions/docker/auth:1
      inputs:
        registry: ${{ vars.CI_REGISTRY }}
        username: ${{ vars.CI_REGISTRY_USER }}
        password: ${{ vars.CI_REGISTRY_PASSWORD }}
```

### Use AWS ECR Credential Helper

```yaml
build-image:
  run:
    - name: docker_auth
      step: registry.gitlab.com/functions/docker/auth:1
      inputs:
        registry: 123456789.dkr.ecr.us-east-1.amazonaws.com
        helper_name: ecr-login
```

### Set Default Credential Store

```yaml
build-image:
  run:
    - name: docker_auth
      step: registry.gitlab.com/functions/docker/auth:1
      inputs:
        store_name: secretservice
```

## How It Works

The function generates a Docker configuration JSON that includes your authentication credentials. When using username/password authentication, credentials are base64-encoded in the standard Docker config format:

```json
{
  "auths": {
    "registry.gitlab.com": {
      "auth": "base64-encoded-credentials"
    }
  }
}
```

The output `DOCKER_AUTH_CONFIG` can be used by Docker and container tools to authenticate when pulling or pushing images.

## Contributing

Contributions are welcome! Please open an issue or merge request.

## License

See the project license for details.
