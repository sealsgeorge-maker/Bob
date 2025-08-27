# GitLab Runner Code Lab: From Build Phases to Native Steps

Welcome to the GitLab Runner team! This code lab will guide you through the evolution of GitLab Runner's execution model, from legacy build phases to modern native steps. By the end, you'll understand key architectural patterns and have hands-on experience modifying the Runner's execution flow.

## Prerequisites

- Go development environment
- GitLab Runner source code checked out
- Basic understanding of GitLab CI/CD concepts
- Familiarity with shell scripting

## Lab Overview

This lab will take you through the evolution of GitLab Runner's execution model:

1. **GitLab CI Steps Fundamentals** - Learn to write and run steps
2. **Build Phases** - Legacy shell-based execution model  
3. **Shim Mode** - Transitional approach bridging scripts and steps
4. **Native Steps** - Modern composable execution model

By the end, you'll understand how steps work from a user perspective and how GitLab Runner executes them under the hood.

## Module 1: GitLab CI Steps Fundamentals

Before diving into GitLab Runner internals, let's understand GitLab CI Steps from a user's perspective. This will give you the foundation to understand what the Runner is actually executing.

### What are GitLab CI Steps?

GitLab CI Steps are reusable, modular units that replace traditional `script` sections in CI/CD jobs. They improve pipeline readability, maintainability, and enable composition of complex workflows.

### Exercise 1.1: Your First Step-Based Job

**Goal**: Create a simple GitLab CI job using steps instead of scripts.

**Steps**:

1. **Create a test project** on GitLab.com (or your GitLab instance)

2. **Add a `.gitlab-ci.yml`** with a traditional script job:
   ```yaml
   traditional_job:
     stage: test
     script:
       - echo "Hello from traditional script"
       - date
       - echo "Task completed"
   ```

3. **Convert to steps** (replace the script job):
   ```yaml
   steps_job:
     stage: test
     run:
       - name: greeting
         script: echo "Hello from steps"
       - name: show_date
         script: date
       - name: completion
         script: echo "Task completed"
   ```

4. **Observe the differences** in job output and structure

**Key Observations**:
- Each step has a name and appears as a separate section in job logs
- Steps run sequentially within the same job context
- Environment and file system changes persist between steps

### Exercise 1.2: Using Pre-built Steps

**Goal**: Use a step from another repository instead of writing custom scripts.

**Steps**:

1. **Find community steps** in the [GitLab Steps catalog](https://gitlab.com/explore/projects?topic=gitlab-steps)

2. **Use a pre-built step** in your job:
   ```yaml
   using_community_steps:
     stage: test
     run:
       - name: setup
         step: gitlab.com/gitlab-org/ci-cd/runner-tools/runner-step-examples/-/hello-world@v1.0
         inputs:
           name: "GitLab Runner Team"
       - name: custom_follow_up
         script: echo "Output was ${{ steps.setup.outputs.greeting }}"
   ```

**Key Learning Points**:
- Steps can have inputs and outputs
- Step outputs are available to subsequent steps via `${{ steps.step_name.outputs.key }}`
- Steps are versioned using Git tags/refs

### Exercise 1.3: Local Step Development with step-runner

**Goal**: Develop and test steps locally before publishing.

**Steps**:

1. **Install step-runner**:
   ```bash
   # Download the latest release for your platform
   curl -L -o step-runner https://gitlab.com/gitlab-org/step-runner/-/releases/latest/downloads/step-runner-linux-amd64
   chmod +x step-runner
   ```

2. **Create a simple step locally**:
   ```bash
   mkdir my-hello-step
   cd my-hello-step
   ```

   Create `step.yml`:
   ```yaml
   spec:
     inputs:
       name:
         type: string
         default: "World"
     outputs:
       message:
         type: string
   ---
   exec:
     command: ["/bin/bash", "-c"]
     args:
       - |
         echo "Hello, ${{ inputs.name }}!"
         echo "message=Hello, ${{ inputs.name }}!" >> ${{ output_file }}
   ```

3. **Test your step locally**:
   ```bash
   step-runner run step.yml --input name="Local Developer"
   ```

4. **Examine the output** and understand the step execution model

**Key Learning Points**:
- Steps have a `spec` section defining inputs/outputs
- The `exec` section defines how the step runs
- Steps communicate via structured output files
- Local testing accelerates development

### Exercise 1.4: Cross-Repository Step References

**Goal**: Create and use steps across different repositories.

**Steps**:

1. **Create a new repository** for your custom step:
   ```
   my-organization/my-custom-step
   ```

2. **Publish your step** (from Exercise 1.3) to this repository:
   ```bash
   git add step.yml
   git commit -m "Add hello step"
   git tag v1.0
   git push origin main --tags
   ```

3. **Reference your step** from your original test project:
   ```yaml
   cross_repo_test:
     stage: test
     run:
       - name: use_my_step
         step: my-organization/my-custom-step@v1.0
         inputs:
           name: "Cross-Repo User"
       - name: show_result
         script: echo "Got: ${{ steps.use_my_step.outputs.message }}"
   ```

**Key Learning Points**:
- Steps are resolved using repository paths and versions
- Git tags provide version control for steps
- Steps can be shared across projects and organizations

### Exercise 1.5: Understanding Step Execution Context

**Goal**: Explore how steps share state and environment.

**Steps**:

1. **Create a multi-step job** that demonstrates state sharing:
   ```yaml
   state_sharing_test:
     stage: test
     run:
       - name: create_file
         script: echo "shared data" > shared.txt
       - name: read_file
         script: cat shared.txt
       - name: set_env
         script: echo "SHARED_VAR=hello" >> $GITHUB_ENV
       - name: use_env
         script: echo "Environment variable: $SHARED_VAR"
   ```

2. **Observe how state persists** between steps

3. **Try step isolation** with containers:
   ```yaml
   container_isolation:
     stage: test
     run:
       - name: step_in_container
         script: echo "Running in container"
         container:
           image: alpine:latest
   ```

**Key Learning Points**:
- Steps in a job share the same file system
- Environment variables can be passed between steps
- Container specification can isolate step execution

## Module 2: Understanding Build Phases (Legacy Architecture)

### Background

GitLab Runner originally executed jobs as a series of shell script phases. Each phase handles a specific aspect of the job lifecycle (clone, cache, script execution, cleanup).

### Key Files to Explore

- `common/build.go` - Core build execution logic
- `shells/abstract.go` - Cross-platform shell script generation
- `common/buildlogger/` - Output processing and logging

### Exercise 1.1: Add Custom Build Stages

**Goal**: Add timing instrumentation around user script execution using build stages.

**Steps**:

1. **Examine existing build stages** in `common/build.go`:
   ```go
   const (
       BuildStageGetSources      BuildStage = "get_sources"
       BuildStageRestoreCache    BuildStage = "restore_cache"
       BuildStageDownloadArtifacts BuildStage = "download_artifacts"
       // ... more stages
   )
   ```

2. **Add new timing stages**:
   - Add `BuildStageTimeStart` and `BuildStageTimeEnd` constants
   - Update `GetStageDescription()` with human-readable descriptions
   - Add stages to `getPredefinedEnv()` for environment variable access

3. **Integrate stages into execution flow** in `executeScript()`:
   - Execute `BuildStageTimeStart` before user scripts
   - Execute `BuildStageTimeEnd` after user scripts

4. **Implement shell script generation** in `shells/abstract.go`:
   - Create `writeTimeStartScript()` - saves current timestamp to temp file
   - Create `writeTimeEndScript()` - calculates and displays execution duration
   - Handle cross-platform timing (Bash, PowerShell, fallbacks)

**Key Learning Points**:
- How GitLab Runner decomposes job execution into discrete phases
- Shell script generation for cross-platform compatibility
- The relationship between Go code and generated shell scripts

### Exercise 1.2: Cross-Platform Shell Generation

**Challenge**: Make your timing code work across Linux, macOS, and Windows.

**Common Cross-Platform Challenges**:
- Different shells have different timing commands and formats
- Millisecond precision isn't available on all platforms with basic `date`
- PowerShell uses different syntax for time operations than bash
- File operations and path handling vary between Windows and Unix-like systems
- You'll need fallback strategies when preferred timing methods aren't available

## Module 3: Shim Mode Implementation (Transitional Architecture)

### Background

As GitLab introduced CI/CD Steps (now Functions), Runner needed to support both legacy script-based jobs and new step-based jobs. Shim mode bridges this gap by converting steps into environment variables that legacy executors can process.

### Key Files to Explore

- `common/network.go` - Job validation and step injection
- Steps are converted to JSON in the `STEPS` environment variable
- Legacy executors process this variable to execute steps

### Exercise 2.1: Step Injection for Non-Native Executors

**Goal**: Automatically inject timing steps into jobs running in shim mode.

**Steps**:

1. **Understand step injection** in `ValidateStepsJobRequest()`:
   - Steps jobs use the shim approach for non-native executors
   - Original steps are stored in `j.Run` as JSON
   - These become the `STEPS` environment variable

2. **Implement step injection function**:
   - Create `injectCPUProfilingIntoJSON()` function
   - Parse existing steps JSON
   - Inject timing steps at beginning and end
   - Return modified JSON

3. **Create timing step definitions**:
   ```go
   startStep := map[string]interface{}{
       "name": "gitlab-runner-timing-start",
       "step": "gitlab.com/gitlab-org/gitlab-runner/-/timing/start@your-branch",
   }
   ```

**Key Learning Points**:
- How Runner handles the transition between script and step-based execution
- JSON manipulation for step definitions
- Environment variable-based job data passing

### Exercise 2.2: Understanding the Shim

**Deep Dive Questions**:
1. Why does shim mode exist? What problem does it solve?
2. How do legacy executors process the `STEPS` environment variable?
3. What are the limitations of shim mode compared to native steps?

## Module 4: Native Steps Architecture (Modern Architecture)

### Background

Native steps represent the future of GitLab Runner. Instead of generating shell scripts, Runner directly manipulates step data structures, enabling more sophisticated job composition and policy enforcement.

### Key Files to Explore

- `steps/steps.go` - Native step processing and injection
- `steps/*/step.yml` - Step definitions and specifications
- Custom Go binaries for step implementation

### Exercise 3.1: Direct Step Manipulation

**Goal**: Inject timing steps directly into the parsed step array.

**Steps**:

1. **Understand step processing** in `addStepsPreamble()`:
   - Steps are unmarshaled from JSON into Go structs
   - Direct manipulation of `stepSchema.Run` array
   - Marshaled back to YAML for execution

2. **Implement step injection**:
   - Create `injectCPUProfilingSteps()` function
   - Use `schema.Step` structs instead of JSON maps
   - Handle step input/output data flow

3. **Build custom timing step**:
   - Create Go binary in `steps/cpu-profile/main.go`
   - Handle start mode (no args) - output current timestamp
   - Handle end mode (with timestamp arg) - calculate duration
   - Output structured JSON for step results

**Key Learning Points**:
- Direct data structure manipulation vs. text processing
- Step input/output mechanisms
- Custom step implementation patterns

### Exercise 3.2: Custom Step Development

**Challenge**: Create a timing step that works in both shim and native modes.

**Implementation Details**:
- Step YAML specifications define inputs/outputs
- Go binary handles the actual timing logic
- JSON output format for structured data
- Cross-executor compatibility considerations

## Module 5: The Future - Full Native Steps Migration

### Background

The current architecture is transitional. The future vision eliminates build phases entirely, running jobs as pure step compositions with pluggable gRPC executors.

### Architecture Vision

Based on the [Script to Steps Migration Blueprint](https://gitlab.com/gitlab-com/content-sites/handbook/-/merge_requests/15068):

- **Composable Architecture**: Replace monolithic executors with pluggable gRPC services
- **Policy Integration**: Administrator-defined policy steps
- **Enhanced Extensibility**: Custom execution environments
- **Backward Compatibility**: Gradual migration path

### Exercise 4.1: Envision the Migration

**Discussion Points**:
1. How would build phases map to native steps?
2. What advantages does native step manipulation provide?
3. How does this enable the pluggable executor vision?

**Optional Implementation**:
If you're feeling ambitious, try replacing a simple build phase (like `BuildStageTimeStart`) with a native step that accomplishes the same goal.

## Testing Your Changes

1. **Build the Runner**:
   ```bash
   go build
   ```

2. **Run a test job** with your instrumented Runner
3. **Observe timing output** in job logs
4. **Test cross-platform compatibility** if possible

## Reflection Questions

1. **Architecture Evolution**: How do the three approaches reflect different architectural philosophies?
2. **Trade-offs**: What are the pros/cons of each timing implementation?
3. **Extensibility**: Which approach provides the most flexibility for future enhancements?
4. **Migration Strategy**: How might you gradually migrate from build phases to native steps?

## Next Steps

- Explore other areas of the Runner codebase
- Read the full [Script to Steps Migration Epic](https://gitlab.com/groups/gitlab-org/-/epics/18315)
- Consider how your timing implementation might evolve with the architecture

---

## 🚨 SPOILER ALERT: Complete Solution Below 🚨

*If you want to work through the exercises yourself, stop reading here!*

### Complete Working Solution

If you want to jump directly to a working implementation or just see the complete diff, you can apply the full solution:

**Base Commit**: `38a09b66adc89ec401eec195202f3d79a61ea0bf` (main branch)

**Complete Diff**: [`code-lab-solution.diff`](./code-lab-solution.diff)

To apply the solution:
```bash
git apply code-lab-solution.diff
```

### Solution Summary

The complete implementation demonstrates all three timing approaches:

1. **Build Phases Implementation** (`common/build.go`, `shells/abstract.go`):
   - Added `BuildStageTimeStart` and `BuildStageTimeEnd` stages
   - Cross-platform shell script generation with Python/date fallbacks
   - File-based timestamp storage and duration calculation

2. **Shim Mode Implementation** (`common/network.go`):
   - JSON manipulation to inject timing steps
   - Automatic step injection for non-native executors
   - Environment variable-based step passing

3. **Native Steps Implementation** (`steps/steps.go`, `steps/cpu-profile/`):
   - Direct Go struct manipulation of step arrays
   - Custom Go binary for timing calculations
   - Structured JSON input/output for step data

### Key Architectural Insights

- **Build Phases**: Shell-based, cross-platform, file-based state passing
- **Shim Mode**: JSON manipulation, environment variable passing  
- **Native Steps**: Direct data structure manipulation, structured I/O

Each approach represents different levels of abstraction and architectural sophistication, showing the evolution from script-based to composable execution models.

---

*Happy coding, and welcome to the GitLab Runner team!* 🚀