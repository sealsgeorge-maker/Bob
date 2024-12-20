---
stage: Verify
group: Runner
info: To determine the technical writer assigned to the Stage/Group associated with this page, see https://handbook.gitlab.com/handbook/product/ux/technical-writing/#assignments
---

# Docker Autoscaler Architecture

The following diagram shows how the Docker Autoscaler executor works with its various components:

```mermaid
flowchart TD
    %% Runner Manager Operations
    A[Job Pending] -->|GitLab API| B[Runner Manager Picks Up Job]
    B --> C[Check Available Instances]
    
    %% Taskscaler Operations
    C --> D{Instance Available?}
    D -->|Yes| E[Use Existing Instance]
    D -->|No| F{Below Max Instances?}
    F -->|No| H[Wait for Instance to Become Available]
    H --> C
    
    %% Fleeting Plugin Operations
    F -->|"gRPC (go-plugin)"| G[Request New Instance via Fleeting Plugin]
    G -->|Cloud Provider API| I[Cloud Provider Creates Instance]
    I --> J[Wait for Instance Ready]
    
    %% Docker Executor Operations
    J --> K[Docker Engine Available]
    E --> L[Connect to Docker Engine]
    K --> L
    L -->|Docker API| M[Start Docker Container]
    M -->|Docker API| N[Execute Job in Container]
    
    %% Instance Connections
    J -.-|"SSH (Linux) or WinRM (Windows)"| K
    E -.-|"SSH (Linux) or WinRM (Windows)"| L
    
    %% Taskscaler Cleanup Operations
    N --> O[Job Complete]
    O --> P{Max Use Count Reached?}
    P -->|Yes| Q[Terminate Instance]
    P -->|No| R[Return Instance to Pool]
    R --> S[Reset Instance State]
    S --> T[Wait for Next Job]
    T --> C
    Q -->|Cloud Provider API| U[Instance Terminated]
    
    %% Styling
    classDef runnerManager fill:#ffcccc,stroke:#333
    classDef taskscaler fill:#ccffcc,stroke:#333
    classDef fleetingPlugin fill:#cce5ff,stroke:#333
    classDef dockerExecutor fill:#ffe5cc,stroke:#333
    classDef endState fill:#e6e6e6,stroke:#333
    
    %% Apply styles
    class A,B runnerManager
    class C,D,E,F,H,P,Q,R,S,T taskscaler
    class G,I,J fleetingPlugin
    class K,L,M,N dockerExecutor
    class O,U endState
    
    %% Legend
    subgraph Legend
        RM[Runner Manager]
        TS[Taskscaler]
        FP[Fleeting Plugin]
        DE[Docker Executor]
    end
    
    class RM runnerManager
    class TS taskscaler
    class FP fleetingPlugin
    class DE dockerExecutor
```

The diagram illustrates the following key components and their interactions:

1. **Runner Manager**: Handles job acquisition and initial orchestration
2. **Taskscaler**: Manages instance lifecycle and availability
3. **Fleeting Plugin**: Interfaces with cloud providers to create and manage instances
4. **Docker Executor**: Handles container operations and job execution

Each component plays a crucial role in the autoscaling process, from job acquisition to instance cleanup.
