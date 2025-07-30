# Overview

IMPORTANT: Your goal is to implement all of these changes described below.
You are going to implement a GitLab gRPC Step to replace the Kuberentes executor.
This step will be fully decoupled from GitLab Runner.
GitLab Runner will not know anything about the step, only having a pointer to the `step.yml`.
When runner is configured to use the step as its executor, it will not use the existing Executor Provider mechanism.
Instead runner will call the step-runner service running locally and pass the required inputs to the step in a Run API call.
GitLab runner will invoke the executor step by running something like this:

```yaml
spec: {}
---
env:
  # job `variables` from job response goes here.
run:
  - name: run_kuberentes_job
    step: ./resources/hello-kubernetes-executor-step
    inputs:
      config:  # k8s executor config from config.toml goes here
      image:   # job image goes here
      service: # job services go here
      steps:   # content of `run` from the job response goes here
```

Note: you don't need to start the step-runner service locally--I will take care of that when starting GitLab Runner locally.

When the local step-runner service receives the request to run the Kubernetes Executor, it will load the `step.yml` file from `resources/hello-kubernetes-executor-step`.
The step will be a gRPC step as defined in `resources/step-runner/pkg/grpc`.
On the first run, step-runner will start the gRPC plugin because the combination of (`config`, `step`) has not yet been seen.
The gRPC step defines `init` to be the provided `config` (`${{ inputs.config }}`) which allows the plugin to connect to the cluster.
Then step-runner will make the `run` call defined in `step.yml` to run the actual steps.
When the pluging receives a run request it knows that it should construct a Pod with the given `services` and `image`, and does so.
Then it connects to the `step-runner` which starts *in the Pod* in the cluster.
The `image` is guaranteed to already contain `step-runner`, you don't need to worry about this.
Once connected to step runner, the plugin will then call `run` on that step runner with the actual job steps, stream the logs back over the `FollowLogs` API.

## Systems and Flow

- GitLab Runner (local)
- Step Runner (local)
- Kubernetes Executor Step (local plugin step)
- Kubernetes Cluster
- Pod in Cluster
- Job Container in Cluster
- Step Runner in Job Container

1. GitLab Runner (local) receives a job
2. GitLab Runner (local) gives the job to Step Runner (as a step)
3. Step Runner starts the Kubernetes Executor Step (as a local plugin)
4. Step Runner gives the job to the Executor Step
5. Executor Step creates a Pod with the services and image
6. Executor Step connects to Step Runner in the Job Container and runs the job
7. Logs stream from Step Runner in the Job Container, to Executor Step, to Step Runner (local), to GitLab Runner

## Implementation Details

In the folder `resources/step-runner` you will find the Step Runner project.
The package `resources/step-runner/pkg/grpc` contains and API, examples and instructions on how to create a gRPC plugin step.
You will find the Kubernetes executor at `executors/kubernetes`.
And you will find its config at `common/config.go`.

### Dependencies

Your step replacement of the Kubernetes executor is going to work quite differently from the current executor.
The step is going to be entirely decoupled from the GitLab runner and will be placed in the directory `resources/hello-kubernetes-executor-step`.
Executor steps MUST have no dependency on larger GitLab Runner codebase.
And likewise GitLab Runner MUST have no direct dependency on the executor step.
GitLab Runner only know which step it will use for job execution (`resources/hello-kubernetes-executor-step/step.yml`) and which inputs to give it.
The Executor may have dependency on Step Runner (`resources/step-runner`) in order to take advantage of the gRPC Step framework.

#### Part One - Delegating Job Execution to a Step

Your work will have two major parts.
The first part will be in GitLab Runner overall to redirect job handling to the executor step instead of the built-in executors.
A good place to do this would be in `commands/multi.go` which is the main command executed when GitLab Runner is processing jobs.
The HTTP response structure from GitLab Rails when receiving a job is `JobResponse` found in `common/network.go`.
That job response includes a field called `run` which is the steps to execute.
You will be receiving only steps under `run` (the new Steps based job), not a script under `script` (the old script based job).
You will also may receive data under `services` which you should also pass to the executor step.
You will also receive an `image` which will already contain `step-runner` in the root (`/step-runner`).
And you will reveive `variables` from the job response will be set as `job` on the `RunRequest` when calling the gRPC step.
These along with the runner `config` will be what you give to the step as inputs.

#### Part Two - Implementing the Step as a Kubernetes Executor Replacement

The second major part of your work will be to write the Kubernetes executor step itself.
This will be placed in the folder `resources/hello-kubernetes-executor-step`.
It will consist of a `step.yml` and a Golang binary implementing a gPRC Step which will run the provided steps in a Kubernetes cluster.
You can learn about gRPC Steps by reading the code in `resources/step-runner/pkg/gprc`.
What the step does will be fundamentally quite similar to what the existing Kubernetes executor does.
It will use the job configuration and job variables to construct a Kubernetes Pod.
It will use job variables provided under `job` in the run request.
These can be accessed with the expression `${{ job.CI_JOB_VARIABLE }}`.
You need these variables because users can configure things like memory and cpu requests through them.
After creating the Pod, it will run the steps by connecting to step-runner inside the job container.

Connecting to the step-runner in the job container will be done by calling the `exec` subresource on the Pod.
The exec will establish a bridge to the step-runner service similar to how the Docker executor does currently.
You can see the Docker executor's connection logic in `executors/docker/internal/exec/steps.go`.
You may assume the job image already has `step-runner` at the root of the filesystem.
When you add the job container to the Pod, you should have the entrypoint start `/step-runner serve` so when the job container starts, it will sit there and wait for steps.
By the way, your gRPC step will need another input called `image` (I forgot about that one).
The proto which describes the service is located in `step-runner/proto/step.proto`.
Step Runner already provides some clients for calling it located at `resources/step-runner/pkg/api/client`.
There is a `basic` and `extended` client, you may select whichever one suits your requirements.

### Rough Plan

It doesn't matter if you do Part 1 or Part 2 first.
They both need to be done.

Here is a rough plan for your work:

- Capture job execution in `multi.go` and instead of using an executor provider, transform the jobs response into steps.
- Call the step-runner service locally (you can assume that it's already running on the default socket).
  This is the step-runner which exists alongside the runner manager, different from the one in the Pod.
- Call Run() and point it to the kubernetes executor step which you will place in `resources/hello-kubernetes-executor-step`.
  Just use a local relative reference for the step you create.
- The inputs will include `config` which is the runner configuration from `config.go` (originally from the `config.toml`).
  This will allow the plugin to configure itself with credentials to access the correct Kubernetes cluster etc.
- The other inputs will be `steps` (from `run`) which is a list of the steps you created from the job response.
  And another input will be `services` which is the list of services specified in the job response.
  And `image` which is the image to use in the Pod as the job container.
- The `variables` will be set as `job` in the `RunRequest` when you call this first step-runner.
- That plugin is going to synthesize the services into a Pod, create it on the cluster, then connect and run the steps.
- Create the Kubernetes step executor which will be a gRPC step.
- Please also create a Makefile in the step directory to build the Golang step and store it under `team/scratch/hello-kubernetes-executor-step/bin`.
  This isn't ideal but that's an easy way for the PoC to exec something.
- This Golang step should use the `config` provided above in order to connect to the correct cluster.
- And it should use the `services` and `image` to create the correct Pod.
  If you want to know how to create the Pod and its services, look at the current behavior of the `kuberentes` executor.
- It should work like that, but this step is in a separate folder `resources/hello-kuberentes-executor-step` and MUST not have any dependency on the larger GitLab Runner project.
  It is allowed to have a dependency on `step-runner` for the gRPC step framework and of course the Kuberentes API and other stuff.
  But the point is to DECOUPLE from Gitlab Runner.
- You do NOT need to update any commands other than `multi.go`.
  DO NOT update `single.go` or any other commands because they just aren't relevant here.