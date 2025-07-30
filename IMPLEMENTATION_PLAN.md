# Implementation Plan for End-to-End PoC

## Current Issues to Fix:
1. **Build Error**: kubernetes executor step main.go has type mismatches
   - executor.New expects kubernetes.Interface but gets map[string]interface{}
   - Need to fix the function signature or parameter passing

2. **Missing Integration**: GitLab Runner needs to actually delegate to step-runner
   - Need to implement the job detection and delegation logic
   - Need to configure runner to use step-runner service

3. **Step-Runner Service**: Need to ensure step-runner can load and run gRPC plugins
   - Service must be running and accessible
   - Plugin loading mechanism must work

4. **Real Kubernetes**: Must connect to actual GKE cluster
   - Need proper kubeconfig setup
   - Need to create real pods, not mocks

## Next Steps:
1. Fix the kubernetes executor step build by correcting type issues
2. Ensure step-runner service can start and load plugins
3. Configure GitLab Runner to delegate step-based jobs to step-runner
4. Test with a real job from gitlab.com
5. Verify logs flow back through the entire chain

## Success Test:
- Submit a simple job to gitlab.com with 'run' steps
- Job should execute in GKE pod
- Logs should appear in GitLab.com interface
