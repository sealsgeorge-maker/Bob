Your goal is to create a script in this directory named `test-only-step.nu` which:

- grabs the current, real GitLab Runner configuration from `~/.gitlab-runner/config`
- translates it into a config expected by the kubernetes executor step located at `resources/hello-kubernetes-executor-step/main.go`
- calls the `run` method on a step-runner located at `resources/step-runner/out/bin/step-runner`
- the run call should point to the step located at `resources/hello-kubernetes-executor-step/step.yml` and provide all required inputs
- `config` should be the config you translated
- image should be `registry.gitlab.com/gitlab-org/ci-cd/runner-tools/workspaces/josephburnett:step-runner`
- services should be an empty array
- steps should be exactly this:

```yaml
spec: {}
---
run:
  - name: greeting
    script: echo hello world
```

This will provide a tool for exercising the hello kuberentes executor step in isolation, so we can continue developing and debugging it.