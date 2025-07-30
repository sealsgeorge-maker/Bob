#!/usr/bin/env nu

# Build all components: gitlab-runner, step-runner, plugin, and push image
def main [--skip-image] {
    print "Building gitlab-runner..."
    go build -o gitlab-runner .
    
    print "Building step-runner..."
    cd resources/step-runner
    go build -o step-runner .
    cd ../..
    
    print "Building plugin..."
    cd resources/hello-kubernetes-executor-step
    go build -o bin/kubernetes-executor-step .
    cd ../..
    
    print "Building pod filter..."
    cd resources/hello-kubernetes-executor-step-pod-filter
    go build -o bin/pod-filter .
    cd ../..
    
    if not $skip_image {
        print "Building and pushing step-runner image..."
        cd resources/step-runner
        make BUILD_OS_ARCH="linux/amd64 linux/arm64" build
        docker buildx build --platform linux/amd64,linux/arm64 -f Dockerfile.legacy -t registry.gitlab.com/gitlab-org/ci-cd/runner-tools/workspaces/josephburnett:step-runner --push .
        cd ../..
        
        print "All builds completed successfully!"
    } else {
        print "All builds completed successfully (image build skipped)!"
    }
}