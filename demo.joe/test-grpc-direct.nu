#!/usr/bin/env nu

# Test script to directly invoke the gRPC plugin
# This bypasses step-runner and calls the kubernetes executor plugin directly

def main [] {
    print "Testing gRPC plugin directly..."
    
    # The plugin expects to be called via gRPC protocol
    # Let's try to understand what it expects
    
    let plugin_path = "./resources/hello-kubernetes-executor-step/bin/plugin"
    
    # Check if plugin exists
    if not ($plugin_path | path exists) {
        print $"Error: Plugin not found at ($plugin_path)"
        exit 1
    }
    
    print "Plugin found, testing direct execution..."
    
    # Try running the plugin directly (this should fail with expected message)
    try {
        let result = (^$plugin_path)
        print $"Result: ($result)"
    } catch { |e|
        print $"Expected error (plugins can't be run directly): ($e.msg)"
    }
    
    print "Plugin test completed"
}