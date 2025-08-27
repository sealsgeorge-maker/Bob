# GitLab Runner Code Lab: From Build Phases to Native Steps

Welcome to the GitLab Runner team! This code lab will guide you through the evolution of GitLab Runner's execution model, from legacy build phases to modern native steps. By the end, you'll understand key architectural patterns and have hands-on experience modifying the Runner's execution flow.

## Prerequisites

- Go development environment
- GitLab Runner source code checked out
- Basic understanding of GitLab CI/CD concepts
- Familiarity with shell scripting

## Lab Overview

This lab demonstrates three different approaches to instrumenting job execution timing, each representing a different era in GitLab Runner's architectural evolution:

1. **Build Phases** - Legacy shell-based execution model
2. **Shim Mode** - Transitional approach bridging scripts and steps
3. **Native Steps** - Modern composable execution model

## Part 1: Understanding Build Phases (Legacy Architecture)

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

**Implementation Hints**:
- Use Python's `time.time()` for consistent millisecond precision
- Fall back to `date` command variants
- Handle PowerShell differently from bash-like shells
- Store timing data in temporary files using `w.TmpFile()`

## Part 2: Shim Mode Implementation (Transitional Architecture)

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

## Part 3: Native Steps Architecture (Modern Architecture)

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

## Part 4: The Future - Full Native Steps Migration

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

<details>
<summary>Click to reveal the complete solution</summary>

### Full Implementation

The complete solution demonstrates all three timing approaches:

#### Build Phases Implementation

**Changes to `common/build.go`**:
```go
// Add new build stages
BuildStageTimeStart   BuildStage = "time_start"
BuildStageTimeEnd     BuildStage = "time_end"

// Add to BuildStages()
stages = append(stages, BuildStageTimeStart, BuildStageTimeEnd)

// Add to GetStageDescription()
BuildStageTimeStart: "Starting user script timing",
BuildStageTimeEnd:   "Ending user script timing",

// Add to executeScript()
err = b.executeStage(scriptCtx, BuildStageTimeStart, executor)
// ... user script execution
timeEndErr := b.executeStage(scriptCtx, BuildStageTimeEnd, executor)
```

**Changes to `shells/abstract.go`**:
```go
// Add script writers
common.BuildStageTimeStart: b.writeTimeStartScript,
common.BuildStageTimeEnd:   b.writeTimeEndScript,

// Cross-platform timing implementation
func (b *AbstractShell) writeTimeStartScript() {
    // Python/date fallback for millisecond precision
    // Store timestamp in temporary file
}

func (b *AbstractShell) writeTimeEndScript() {
    // Read start time, calculate duration
    // Output: "User script execution time: X milliseconds"
}
```

#### Shim Mode Implementation

**Changes to `common/network.go`**:
```go
// Inject profiling steps for shim mode
modifiedRun, err := injectCPUProfilingIntoJSON(j.Run)
j.Variables = append(j.Variables, JobVariable{
    Key: "STEPS",
    Value: modifiedRun,
})

func injectCPUProfilingIntoJSON(jsonSteps string) (string, error) {
    // Parse JSON, inject timing steps, reserialize
}
```

#### Native Steps Implementation

**Changes to `steps/steps.go`**:
```go
// Direct step array manipulation
stepSchema.Run = injectCPUProfilingSteps(stepSchema.Run)

func injectCPUProfilingSteps(userSteps []schema.Step) []schema.Step {
    // Create timing steps using schema.Step structs
    // Inject at beginning and end of step array
}
```

**Custom timing binary** (`steps/cpu-profile/main.go`):
```go
// Start mode: output current timestamp
// End mode: calculate elapsed time
// Structured JSON output for step results
```

### Key Insights

1. **Build Phases**: Shell-based, cross-platform, file-based state passing
2. **Shim Mode**: JSON manipulation, environment variable passing
3. **Native Steps**: Direct data structure manipulation, structured I/O

Each approach shows different levels of abstraction and architectural sophistication, representing the evolution from script-based to composable execution models.

</details>

---

*Happy coding, and welcome to the GitLab Runner team!* 🚀