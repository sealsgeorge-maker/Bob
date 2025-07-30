# gRPC Steps

You are going to implement a new type of step called `gprc`.

Currently there are two kinds of steps: `exec` and `run` (`steps`).
The exec step models a system exec API call to run another binary.
It includes the command to run, the working directory and the environment to include.
The run step (called "steps" in proto) models a sequence of steps to run.
So at the end, the current steps model is a tree of steps whose leaves are system exec's.

Both types of step support the concept of "delegation".
Delegation is specified in the step `spec` section under `outputs`.
A step which supports `outputs:delegate` takes over responsibility entirely for running the steps and returning a completed `StepResult`.
An example is https://gitlab.com/components/action-runner/-/blob/main/step.yml which takes over execution of a GitHub Action and returns a completed result in the format of a step runner `StepResult` proto.
One limitation of delegating executon to an `exec` step is that we don't get to see the results until they are complete.
And we cannot add other gRPC APIs to interact with the run such as a `Debug` API call.

We are going to introduce a new step type called `grpc` alongside `exec` and `run`.
The new type will have a structure that looks like this:

```yaml
spec:
  inputs:
    config:
      type: object
    steps:
      type: string
  outputs: delegate
---
gprc:
  init: {}                           # Configuration of the gRPC plugin static or derived from inputs
  plugin: ${{ step_dir }}/grpc-step  # Where to find the plugin binary
  run:                               # A `RunRequest` in exactly the proto format which will be issues to the plugin, minus `id`.
    work_dir: ${{ work_dir }}
    env: ${{ env }}
    job:
      variables: []
```

GRPC steps will always be Hashicorp Go-plugin binaries.
These plugins will serve exactly the `StepRunner` service interface of `Run`, `Close`, `FollowLogs`, `Status` and a new API `Init`.
The new `Init` API will take only a opaque sequence of bytes which it will interpret as initialization configuration.
The `grpc:init` field will be the exact inputs to the `Init()` API after a plugin has started.
The `grpc:plugin` field is the binary plugin, usually located within the step directory.
The `gprc:run` fiels is the `Run` request exactly to issue to the plugin over gRPC (minus the `id` field which step runner comes up with on the fly for idempotence).

The Step Runner will be responsible for starting, deduplicating and stopping grpc steps.
The full path of the `step.yml` file for the gRPC is what we'll call the "step version".
Step Runner uses a compound key of "step version" + "gprc:plugin" + "grpc:init" to deduplicate plugins.
If the same step want to start the same binary with the same init, then it's interchangable with a previously started (gprc) step plugin with the same key.
One implication is that gRPC steps MUST support concurrent runs requests.

## Changes required

You must do at least the following:

1. Implement the new `grpc` type in the CI config schema.
   This schema is located at `schema/step.json` which is a JSON schema defining what a valid `step.yml` may contain. Note that `step.yml` is split into two documents, the
   `spec` and the implementation. The spec is defined in `spec.json`. But you only
   need to modify `step.json`. You can think of the spec like the function "signature"
   and the second step document as the "implementation". We are creating a new implementation mechanism. You will need also to add this new type to the Golang
   types in `step.go`. The two models are complimentary and the Golang was originally
   generated from the schema, but now you need to just update them both.
2. Add the `grpc` type to the protobuf model. This is the model that step runner will
   actually operated on and represents what will go over the wire.
   This isn't exactly true today because we are delivering steps as a CI config string
   in the Run API, but don't worry about it for now. Just add `grpc` type to the protobuf
   and also implement the compiler methods to turn the CI config into the protobuf.
   The main compiler can be found at `schema/compile.go`.
3. Add a new plugin lifecycle management package in the step runner binary. This package
   will be responsible to keeping track of which plugins are running, starting plugins
   when necessary, determining when two plugin requests are the same (deduplicating) and
   shutting down all the plugins when the step runner is shutting down. We could add logic
   to expire plugins when not used for a while, but we don't need to do that yet.
4. Implement another method called `GetResult` which will get a single `StepResult`
   from the Run request, blocking until it is complete. This will be used in order to
   stitch the result back into the higher level tree. This is like the step result that
   an exec delegation returns in the output file.
5. Update the step runner to handle the new `gprc` type. When encountered it should be
   handled like an `exec` that is delegating. It should use the plugin lifecycle
   management package to start the plugin or fetch a previously running plugin (it shouldn't know or care which).
   Then it should use that plugin to make the Run API call just like what's found in
   the `step.yml`. Of course it will need to do interpolation and expansion of the `gprc:run` parameters before making the API call.
   Then it should use the FollowLogs API on the plug to send logs back upstream, just
   like we send our exec outputs back as the log.
6. While streaming the logs, step runner should also call and block on `GetResult`
   until the step completes. This should be used to complete the step execution, just
   like when exec returns.
7. Implement a gRPC library (just a package under `pkg`) for creating gRPC steps.
   It must something that takes care of the plumbing of a Hashicorp Go-plugin binary.
   You can use the StepRunner service proto which should have the definition you need
   once you've added the Init method.

After you implementation I should be able to write a gRPC step by extending the
plugin library you wrote. I should be able to just handle the Run request in a way
that makes sense to me in Golang. And then I can build and point to this binary
when writing a `step.yml` file.