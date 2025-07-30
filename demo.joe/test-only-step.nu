#!/usr/bin/env nu

# Test script for the hello-kubernetes-executor-step in isolation
# This script grabs the GitLab Runner configuration, translates it for the kubernetes executor step,
# and calls the step-runner binary with the required inputs

def main [] {
    print "Starting test-only-step.nu..."
    
    # Path to GitLab Runner config
    let config_path = "~/.gitlab-runner/config.toml"
    
    # Check if config file exists
    if not ($config_path | path expand | path exists) {
        print $"Error: GitLab Runner config file not found at ($config_path)"
        exit 1
    }
    
    print $"Reading GitLab Runner configuration from ($config_path)..."
    
    # Read the GitLab Runner configuration
    let runner_config = (open ($config_path | path expand))
    
    # Extract kubernetes executor configuration
    let kubernetes_config = extract_kubernetes_config $runner_config
    
    print "Translating configuration for kubernetes executor step..."
    
    # Translate the configuration to the format expected by the kubernetes executor step
    let translated_config = translate_config $kubernetes_config
    
    # Define the predefined steps as a structured object
    let steps_data = {
        run: [
            {
                name: "greeting",
                script: "echo hello world"
            }
        ]
    }
    
    # Define the image and services
    let image = "registry.gitlab.com/gitlab-org/ci-cd/runner-tools/workspaces/josephburnett:step-runner"
    let services = []
    
    # Path to the step-runner binary
    let step_runner_path = "resources/step-runner/out/bin/step-runner"
    
    # Check if step-runner binary exists
    if not ($step_runner_path | path exists) {
        print $"Error: step-runner binary not found at ($step_runner_path)"
        print "Please build the step-runner binary first"
        exit 1
    }
    
    # Path to the step.yml file
    let step_yml_path = "./resources/hello-kubernetes-executor-step/step.yml"
    
    # Check if step.yml exists
    if not ($step_yml_path | path exists) {
        print $"Error: step.yml not found at ($step_yml_path)"
        exit 1
    }
    
    print "Calling step-runner with the translated configuration..."
    
    # Call the step-runner binary with the run method
    call_step_runner $step_runner_path $step_yml_path $translated_config $image $services $steps_data
}

# Extract kubernetes executor configuration from the GitLab Runner config
def extract_kubernetes_config [config_content: record] {
    print "Extracting kubernetes executor configuration..."
    
    # Find the kubernetes executor runner
    let kubernetes_runner = ($config_content.runners | where executor == "kubernetes" | first)
    
    if ($kubernetes_runner | is-empty) {
        print "Error: No kubernetes executor found in configuration"
        exit 1
    }
    
    # Extract kubernetes configuration
    let kubernetes_config = ($kubernetes_runner.kubernetes | default {})
    
    return $kubernetes_config
}

# Translate the GitLab Runner kubernetes config to the format expected by the step
def translate_config [kubernetes_config: record] {
    print "Translating kubernetes configuration..."
    
    # Create the configuration structure expected by the kubernetes executor step
    let translated = {
        host: ($kubernetes_config | get -i host | default ""),
        cert_file: ($kubernetes_config | get -i cert_file | default ""),
        key_file: ($kubernetes_config | get -i key_file | default ""),
        ca_file: ($kubernetes_config | get -i ca_file | default ""),
        bearer_token: ($kubernetes_config | get -i bearer_token | default ""),
        namespace: ($kubernetes_config | get -i namespace | default "default"),
        namespace_per_job: ($kubernetes_config | get -i namespace_per_job | default false),
        image: ($kubernetes_config | get -i image | default "ubuntu:20.04"),
        service_account: ($kubernetes_config | get -i service_account | default ""),
        image_pull_secrets: ($kubernetes_config | get -i image_pull_secrets | default []),
        cpu_limit: ($kubernetes_config | get -i cpu_limit | default "1000m"),
        memory_limit: ($kubernetes_config | get -i memory_limit | default "2Gi"),
        cpu_request: ($kubernetes_config | get -i cpu_request | default "100m"),
        memory_request: ($kubernetes_config | get -i memory_request | default "128Mi"),
        poll_interval: ($kubernetes_config | get -i poll_interval | default 5),
        poll_timeout: ($kubernetes_config | get -i poll_timeout | default 300),
        cleanup_grace_period_seconds: ($kubernetes_config | get -i cleanup_grace_period_seconds | default 30)
    }
    
    return $translated
}

# Call the step-runner binary with the specified inputs
def call_step_runner [
    step_runner_path: string,
    step_yml_path: string,
    config: record,
    image: string,
    services: list,
    steps: record
] {
    print "Executing step-runner..."
    
    # Convert all inputs to JSON strings consistently
    let config_json = ($config | to json)
    let services_json = ($services | to json)
    let steps_json = ($steps | to json)

    print $"Config JSON: ($config_json)"
    print $"Services JSON: ($services_json)"
    print $"Steps JSON: ($steps_json)"
    
    try {
        # Call the step-runner binary with the run command
        # The step-runner expects the step format as "step: [path]"
        let result = (run-external $step_runner_path 
            "run" 
            $"step: ($step_yml_path)"
            "--inputs" 
            $"config=($config_json)"
            "--inputs" 
            $"image=($image)"
            "--inputs" 
            $"services=($services_json)"
            "--inputs" 
            $"steps=($steps_json)")
        
        print $"step-runner result: ($result)"
        
        print "Test completed successfully!"
        
    } catch { |e|
        print $"Error calling step-runner: ($e.msg)"
        print $"Error details: ($e)"
        exit 1
    }
}