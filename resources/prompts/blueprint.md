---
title: Step-Driven GitLab Runner Architecture with Pluggable gRPC Executors
status: proposed
creation-date: "2025-01-30"
authors: [ "@josephburnett" ]
coaches: [ "@josephburnett" ]
dris: [ "@josephburnett" ]
owning-stage: "~devops::verify"
participating-stages: []
toc_hide: true
---

{{< engineering/design-document-header >}}

## Summary

This design document presents a fundamental architectural transformation of GitLab Runner from a monolithic executor framework to a composable, step-driven architecture with pluggable gRPC executors. The proposal introduces a new "step" executor type that delegates job execution to external step plugins via the step-runner service, enabling complete decoupling of execution logic from the core runner process.

The architecture replaces built-in executors (Kubernetes, Docker, Shell, etc.) with standalone gRPC plugins that implement the same functionality while providing extension points for user-written custom executors and policy enforcement steps. This transformation leverages the existing step-runner framework and expands the gRPC plugin ecosystem from capacity management (Fleeting) to encompass the entire execution pipeline.

Key innovations include: (1) a new `grpc` step type that enables bidirectional communication with plugins, (2) intelligent plugin lifecycle management with deduplication, (3) policy steps that allow administrator control over execution environments, and (4) a unified interface that supports both legacy script-based jobs and native step-based jobs through transparent compilation.

## Motivation

GitLab Runner's current monolithic architecture presents several challenges that limit its extensibility, maintainability, and ability to serve diverse user needs. These challenges have grown more pronounced as the platform scales and users require increasingly specialized execution environments.

### Current Architectural Limitations

**Monolithic Executor Framework**: All executor logic is embedded within the GitLab Runner binary, making it difficult to add new executor types, customize execution behavior, or maintain independent versioning cycles for different execution capabilities.

**Limited Extensibility**: Users requiring custom execution environments must either modify GitLab Runner source code or use the limited "custom executor" which lacks native integration with GitLab features like artifact management, service containers, and real-time log streaming.

**Configuration Complexity**: The runner configuration file has become increasingly complex, with different sections for each executor type and limited validation capabilities, making it difficult to manage and troubleshoot in large deployments.

**Coupling Between Components**: Execution logic is tightly coupled with runner infrastructure, making it challenging to test executors independently, implement new features, or provide consistent behavior across different executor types.

**Policy Enforcement Limitations**: Administrators have limited ability to enforce organizational policies on job execution environments, such as constraining resource usage, applying security policies, or modifying container specifications.

### Opportunities

**Decoupled Architecture**: Moving to a plugin-based architecture enables independent development, testing, and deployment of executor functionality while maintaining backward compatibility with existing configurations.

**Enhanced Extensibility**: gRPC-based plugins provide a rich interface that supports all GitLab Runner features including real-time log streaming, artifact management, debugging capabilities, and service container management.

**User Empowerment**: Users can write custom executors that integrate seamlessly with GitLab's CI/CD pipeline, enabling solutions for specialized environments like edge computing, specialized hardware, or compliance-constrained environments.

**Policy and Governance**: Policy steps enable administrators to enforce organizational standards, security requirements, and resource constraints through composable, reusable components.

**Debugging and Observability**: The gRPC interface enables advanced debugging capabilities, including breakpoints, step-through debugging, and real-time inspection of job execution environments.

### Goals

- **Executor Decoupling**: Replace monolithic built-in executors with standalone gRPC plugins that implement the same functionality
- **Plugin Framework**: Establish a comprehensive gRPC plugin framework that supports all GitLab Runner features including log streaming, artifact management, and debugging
- **Backward Compatibility**: Ensure existing GitLab Runner configurations and job definitions continue to work without modification
- **Policy Integration**: Enable administrator-defined policy steps that can modify, validate, or enhance job execution environments
- **Extensibility Platform**: Provide a platform for users to implement custom executors that integrate fully with GitLab's CI/CD ecosystem
- **Debugging Infrastructure**: Support advanced debugging capabilities including breakpoints and interactive debugging across the plugin boundary

### Non-Goals

- **Performance Optimization**: While decoupling may enable future performance improvements, this change prioritizes architectural flexibility over immediate performance gains
- **Breaking Changes**: This proposal does not introduce breaking changes to existing GitLab Runner APIs or configuration formats
- **Runner Core Modification**: The proposal does not require significant changes to GitLab Runner's core job processing logic beyond delegation
- **Immediate Migration**: Existing built-in executors will continue to function alongside the new plugin architecture during transition
- **Protocol Changes**: The proposal does not modify GitLab's job API or communication protocols with GitLab Rails

## Proposal

The proposed architecture introduces a new `step` executor type that delegates job execution to external plugins via the step-runner service. This approach leverages the existing step-runner framework while expanding its capabilities to support full executor replacement.

### Core Architecture Components

**Step Executor**: A new, lightweight executor type in GitLab Runner that identifies step-based jobs and delegates execution to the step-runner service via gRPC.

**gRPC Step Framework**: An enhanced step-runner capability that supports gRPC plugins implementing the full StepRunner service interface, including `Init`, `Run`, `Close`, `FollowLogs`, `Status`, and `GetResult`.

**Plugin Lifecycle Management**: Intelligent management of plugin processes with deduplication based on step path, plugin binary, and initialization configuration, ensuring efficient resource usage.

**Executor Step Plugins**: Standalone gRPC plugins that implement executor functionality (Kubernetes, Docker, Shell, etc.) with no dependencies on GitLab Runner core.

**Policy Step Framework**: Extension points for administrator-defined steps that can validate, modify, or enhance execution environments before job execution.

### Execution Flow

1. **Job Reception**: GitLab Runner receives a job with either traditional `script` content or native `run` steps
2. **Step Compilation**: Jobs are compiled into a standardized step format, with script-based jobs wrapped in compatibility steps
3. **Executor Selection**: The step executor identifies the appropriate executor plugin based on runner configuration
4. **Plugin Invocation**: Step-runner loads and initializes the executor plugin, applying any configured policy steps
5. **Environment Creation**: The executor plugin creates the execution environment (Kubernetes pod, Docker container, etc.)
6. **Job Execution**: Steps are executed in the environment with real-time log streaming back through the plugin chain
7. **Resource Cleanup**: The plugin manages environment lifecycle and cleanup

### Plugin Interface

Executor plugins implement the `StepPlugin` interface:

```go
type StepPlugin interface {
    Init(config []byte) error
    Run(ctx context.Context, request *RunRequest) (*RunResponse, error)
    Close(ctx context.Context, request *CloseRequest) (*CloseResponse, error)
    FollowLogs(ctx context.Context, request *FollowLogsRequest, stream StepRunner_FollowLogsServer) error
    Status(ctx context.Context, request *StatusRequest) (*StatusResponse, error)
    GetResult(ctx context.Context, request *GetResultRequest) (*GetResultResponse, error)
}
```

### Configuration Example

Runner configuration remains familiar while pointing to plugin steps:

```toml
[[runners]]
  name = "kubernetes-runner"
  url = "https://gitlab.com/"
  token = "runner-token"
  executor = "step"
  
  [runners.step]
    step = "./plugins/kubernetes-executor-step"
    
  [runners.kubernetes]
    # Existing kubernetes configuration preserved
    namespace = "gitlab-runner"
    cpu_limit = "1000m"
    memory_limit = "2Gi"
    
    [[runners.kubernetes.policy]]
      pod_filter_step = "./plugins/security-policy-step"
      pod_filter_inputs = { schema = "company-security-schema.json" }
```

Step definition for executor plugins:

```yaml
spec:
  inputs:
    config:
      type: object
      description: "Runner configuration"
    image:
      type: string
      description: "Job container image"
    services:
      type: array
      description: "Service containers"
    steps:
      type: object
      description: "Compiled job steps"
  outputs: delegate
---
grpc:
  plugin: ./bin/kubernetes-executor-step
  init: "${{ inputs.config }}"
  run:
    work_dir: "${{ work_dir }}"
    env: "${{ env }}"
    job:
      variables: "${{ job.variables }}"
    inputs:
      image: "${{ inputs.image }}"
      services: "${{ inputs.services }}"
      steps: "${{ inputs.steps }}"
```

## Supporting Evidence

This design is supported by proof-of-concept implementations that demonstrate the feasibility of the proposed architecture:

**Merge Requests:**
- **GitLab Runner Integration**: [MR 5748](https://gitlab.com/gitlab-org/gitlab-runner/-/merge_requests/5748) - Step executor implementation and job delegation
- **gRPC Steps Framework**: [MR 270](https://gitlab.com/gitlab-org/step-runner/-/merge_requests/270) - gRPC plugin support in step-runner
- **Kubernetes Executor Plugin**: [MR 1](https://gitlab.com/josephburnett/hello-kubernetes-executor-step/-/merge_requests/1) - Standalone Kubernetes executor step
- **Policy Framework**: [MR 2](https://gitlab.com/josephburnett/hello-kubernetes-executor-step-pod-filter/-/merge_requests/2) - Pod filtering policy step
- **Debugging API**: [MR 168](https://gitlab.com/gitlab-org/step-runner/-/merge_requests/168) - Debug API implementation

**Documentation:**
- **Demo Video**: [End-to-End Demonstration](https://www.youtube.com/watch?v=5FoeeRnpBV8)
- **Architecture Overview**: `resources/prompts/kubernetes-executor-step.md`
- **gRPC Framework**: `resources/prompts/grpc-steps.md`
- **Demo Transcript**: `resources/prompts/demo-video-and-transcription.md`

## Design and implementation details

### gRPC Step Framework

The step-runner framework is enhanced to support gRPC plugins through a new `grpc` step type alongside existing `exec` and `run` types.

**Step Schema Definition**:
```yaml
grpc:
  plugin: ${{ step_dir }}/plugin-binary    # Plugin executable path
  init: {}                                 # Plugin initialization configuration
  run:                                     # RunRequest template for plugin invocation
    work_dir: ${{ work_dir }}
    env: ${{ env }}
    job:
      variables: ${{ job.variables }}
```

**Plugin Lifecycle Management**:
- **Deduplication Key**: Combination of step path + plugin path + init configuration
- **Process Management**: Hashicorp go-plugin framework for cross-platform process management
- **Resource Tracking**: Plugin registry tracks active plugins and manages shutdown
- **Concurrent Support**: Plugins must support multiple concurrent run requests

**Enhanced StepRunner Service**:
The service interface is extended with a new `Init` method for plugin configuration:

```protobuf
service StepRunner {
  rpc Init(StepInitRequest) returns (StepInitResponse);
  rpc Run(RunRequest) returns (RunResponse);
  rpc Close(CloseRequest) returns (CloseResponse);
  rpc FollowLogs(FollowLogsRequest) returns (stream FollowLogsResponse);
  rpc Status(StatusRequest) returns (StatusResponse);
  rpc GetResult(GetResultRequest) returns (GetResultResponse);
}
```

### GitLab Runner Integration

GitLab Runner integration requires minimal changes, focused on the new step executor:

**Step Executor Implementation** (`executors/step/step.go`):
```go
type executor struct {
    executors.AbstractExecutor
}

func (s *executor) Prepare(options common.ExecutorPrepareOptions) error {
    // Preparation handled by plugin
    return nil
}

func (s *executor) Run(cmd common.ExecutorCommand) error {
    // Execution handled by plugin
    return nil
}
```

**Job Processing Delegation** (`commands/multi.go`):
```go
func (mr *RunCommand) shouldUseStepExecutor(runner *common.RunnerConfig, jobData *common.JobResponse) bool {
    return runner.Executor == "step"
}

func (mr *RunCommand) processJobWithStep(runner *common.RunnerConfig, trace common.JobTrace, jobData *common.JobResponse, buildSession *session.Session) error {
    // Create step-runner client
    stepClient, err := mr.createStepRunnerClient()
    
    // Transform job data into step request
    runRequest, err := mr.createStepRequest(runner, jobData, buildSession)
    
    // Execute via step-runner
    err = stepClient.StartJob(ctx, runRequest)
    
    // Stream logs and wait for completion
    go mr.followLogs(ctx, stepClient, runRequest.Id, trace)
    status, err := stepClient.WaitForCompletion(ctx, runRequest.Id)
    
    return err
}
```

### Kubernetes Executor Plugin

The Kubernetes executor plugin demonstrates the full capabilities of the plugin architecture:

**Plugin Structure**:
```
resources/hello-kubernetes-executor-step/
├── bin/kubernetes-executor-step         # gRPC plugin binary
├── step.yml                             # Step definition
├── main.go                              # Plugin implementation
├── internal/
│   ├── executor/executor.go             # Kubernetes execution logic
│   └── types/types.go                   # Configuration types
└── examples/                            # Usage examples
```

**Core Implementation**:
```go
type KubernetesExecutorStep struct {
    *grpc.BaseStepPlugin
    kubeClient kubernetes.Interface
    config     *KubernetesConfig
}

func (k *KubernetesExecutorStep) Init(config []byte) error {
    // Parse kubernetes configuration
    if err := json.Unmarshal(config, &k.config); err != nil {
        return err
    }
    
    // Create kubernetes client
    k.kubeClient, err = k.createKubernetesClient(k.config)
    return err
}

func (k *KubernetesExecutorStep) Run(ctx context.Context, request *steprunnerproto.RunRequest) (*steprunnerproto.RunResponse, error) {
    // Start base execution
    resp, err := k.BaseStepPlugin.Run(ctx, request)
    if err != nil {
        return nil, err
    }
    
    // Execute step logic asynchronously
    go k.executeKubernetesJob(ctx, request)
    
    return resp, nil
}

func (k *KubernetesExecutorStep) executeKubernetesJob(ctx context.Context, request *steprunnerproto.RunRequest) {
    // Create pod specification
    pod, err := k.createPod(ctx, request)
    
    // Apply policy filters
    pod, err = k.applyPolicyFilters(ctx, pod)
    
    // Create pod in cluster
    pod, err = k.kubeClient.CoreV1().Pods(k.config.Namespace).Create(ctx, pod, metav1.CreateOptions{})
    
    // Wait for pod readiness
    err = k.waitForPodReady(ctx, pod)
    
    // Connect to step-runner in pod
    client, err := k.createPodStepRunnerClient(ctx, pod)
    
    // Execute job steps in pod
    result, err := k.executeStepsInPod(ctx, client, request)
    
    // Complete the step
    k.CompleteStep(request.Id, result)
}
```

### Policy Framework

Policy steps enable administrators to enforce organizational standards and security requirements:

**Policy Configuration**:
```toml
[[runners.kubernetes.policy]]
  pod_filter_step = "./plugins/security-policy-step"
  pod_filter_inputs = { 
    schema = "security-schema.json",
    max_memory = "8Gi",
    allowed_images = "registry.company.com/*"
  }

[[runners.kubernetes.policy]]
  pod_filter_step = "./plugins/resource-optimizer-step"
  pod_filter_inputs = { 
    cpu_efficiency_target = 0.8,
    memory_efficiency_target = 0.7
  }
```

**Policy Step Implementation**:
```go
type SecurityPolicyStep struct {
    schema *jsonschema.Schema
    config *SecurityConfig
}

func (p *SecurityPolicyStep) validatePodSpec(pod *corev1.Pod) error {
    // Validate against JSON schema
    if err := p.schema.Validate(pod); err != nil {
        return fmt.Errorf("security policy violation: %w", err)
    }
    
    // Check image registry
    for _, container := range pod.Spec.Containers {
        if !p.config.AllowedImageRegistries.Match(container.Image) {
            return fmt.Errorf("image %s not from allowed registry", container.Image)
        }
    }
    
    return nil
}
```

### Debugging Infrastructure

The gRPC interface enables advanced debugging capabilities:

**Debug API Extension**:
```protobuf
service StepRunner {
  // ... existing methods ...
  rpc SetBreakpoint(SetBreakpointRequest) returns (SetBreakpointResponse);
  rpc Step(StepRequest) returns (StepResponse);
  rpc Continue(ContinueRequest) returns (ContinueResponse);
  rpc Inspect(InspectRequest) returns (InspectResponse);
}
```

**Debugging Flow**:
1. User sets breakpoints via GitLab CLI or web interface
2. Breakpoint requests propagate through the plugin chain
3. Execution pauses at breakpoints, allowing inspection
4. Users can inspect environment variables, file systems, and running processes
5. Step-through debugging works across plugin boundaries

### Migration Strategy

The migration strategy ensures backward compatibility while enabling gradual adoption:

**Phase 1: Plugin Framework** (Implemented)
- gRPC step framework in step-runner
- Plugin lifecycle management
- Base plugin infrastructure

**Phase 2: Reference Implementation** (Implemented)
- Kubernetes executor plugin
- Policy framework demonstration
- End-to-end testing

**Phase 3: Executor Migration** (Future)
- Docker executor plugin
- Shell executor plugin
- Custom executor replacement

**Phase 4: Configuration Migration** (Future)
- Automatic configuration translation
- Deprecation of built-in executors
- Migration tools and documentation

**Backward Compatibility**:
- Existing executor configurations continue to work
- Script-based jobs are automatically wrapped in compatibility steps
- No changes to GitLab Rails job API
- Gradual migration timeline with extensive testing

## Alternative Solutions

### Custom Executor Enhancement

**Description**: Enhance the existing custom executor to provide better integration with GitLab features.

**Pros**:
- Minimal architectural changes required
- Faster implementation timeline
- Lower risk of breaking existing functionality

**Cons**:
- Limited extensibility compared to gRPC plugins
- Still requires custom executor configuration complexity
- Doesn't solve the fundamental coupling issues
- No support for advanced features like debugging or policy enforcement

### Webhook-Based Executor

**Description**: Implement executor plugins through HTTP webhooks rather than gRPC.

**Pros**:
- Language-agnostic plugin development
- Simpler deployment model for some environments
- Familiar HTTP-based integration pattern

**Cons**:
- Lacks real-time bidirectional communication for log streaming
- Higher latency for frequent communication
- More complex authentication and security model
- No built-in support for debugging capabilities

### Container-Based Executors

**Description**: Package executors as container images that communicate via shared volumes or network protocols.

**Pros**:
- Strong isolation between executor and runner
- Simplified deployment and versioning
- Platform-independent execution

**Cons**:
- Increased complexity for local development and testing
- Performance overhead from container orchestration
- More complex communication patterns
- Resource overhead for container management

### Do Nothing

**Description**: Continue with the current monolithic architecture and address limitations through incremental improvements.

**Pros**:
- No architectural risk or migration complexity
- Continues to support existing use cases
- Minimal development investment required

**Cons**:
- Fails to address fundamental extensibility limitations
- Continues coupling between execution and runner infrastructure
- Limits GitLab's ability to support diverse user requirements
- Misses opportunity for enhanced debugging and policy enforcement
- Prevents users from solving their own execution environment challenges

The proposed gRPC plugin architecture provides the best balance of extensibility, flexibility, and backward compatibility while enabling advanced features that are not possible with alternative approaches.

## Implementation Challenges

### Plugin Lifecycle Management
- **Discovery and Loading**: Plugins must be discovered, validated, and loaded dynamically based on step references
- **Version Compatibility**: Managing compatibility between runner versions and plugin versions across different deployment environments
- **Failure Handling**: Graceful degradation when plugins fail to start, become unresponsive, or crash during execution
- **Resource Management**: Preventing plugin resource leaks, managing plugin memory usage, and ensuring proper cleanup on shutdown
- **Security**: Validating plugin authenticity, sandboxing plugin execution, and managing plugin permissions
- **Deduplication Logic**: Complex algorithms for determining when plugins can be shared vs. when new instances are required

### Deployment and Operations Complexity
- **Distribution**: Mechanism for distributing, versioning, and updating plugins across runner fleets
- **Configuration Management**: Managing plugin-specific configuration alongside runner configuration, including validation and schema evolution
- **Monitoring and Observability**: Comprehensive observability into plugin health, performance metrics, and failure modes
- **Debugging Distributed Systems**: Troubleshooting issues that span multiple processes and gRPC boundaries
- **Plugin Registry**: Centralized or distributed registry for plugin discovery and metadata management
- **Rollback Strategies**: Safe rollback mechanisms when plugin updates cause issues

### Development and Maintenance
- **Plugin SDK**: Comprehensive SDK and tooling for plugin development, testing, and debugging
- **API Stability**: Maintaining backward compatibility in plugin APIs while evolving functionality
- **Testing Strategy**: Integration testing across plugin boundaries and end-to-end validation
- **Documentation**: Comprehensive documentation for plugin developers and operators

## Implementation Status

This design document describes the target architecture for production implementation. A proof-of-concept has been developed to validate the feasibility of this approach, demonstrating end-to-end job execution through the proposed architecture with real Kubernetes clusters and GitLab.com integration.

The production implementation will require:
- **Requirements Breakdown**: Detailed analysis and breakdown into implementable issues
- **Comprehensive Testing Strategy**: Unit, integration, and end-to-end testing across all components
- **Migration Planning**: Phased migration approach with backward compatibility guarantees
- **Plugin Management Tooling**: Tools for plugin development, deployment, and lifecycle management
- **Security Review**: Comprehensive security analysis of the plugin architecture and sandboxing mechanisms
- **Performance Validation**: Benchmarking and optimization to ensure acceptable performance characteristics
- **Documentation and Training**: Complete documentation for users, administrators, and plugin developers