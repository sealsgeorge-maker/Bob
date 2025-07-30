#!/usr/bin/env nu

# Follow logs from both gitlab-runner and step-runner processes, and auto-detect pod logs
def main [] {
    let gitlab_runner_log = "demo.joe/gitlab-runner.log"
    let step_runner_log = "demo.joe/step-runner.log"
    
    # Check which log files exist
    let gitlab_exists = ($gitlab_runner_log | path exists)
    let step_exists = ($step_runner_log | path exists)
    
    if not $gitlab_exists and not $step_exists {
        print "No log files found. Make sure to start the services first."
        return
    }
    
    print "Following logs with auto pod detection (press Ctrl+C to stop)..."
    print "================================================================\n"
    
    if $gitlab_exists {
        print $"🦊 GitLab Runner logs: ($gitlab_runner_log)"
    }
    
    if $step_exists {
        print $"🏃 Step Runner logs: ($step_runner_log)"
    }
    
    print "🚀 Pod logs will be automatically detected and followed"
    print "\n================================================================\n"
    
    # Function to start following a pod's logs with retry
    def start_following_pod [pod_name: string] {
        print $"✅ Found new pod: ($pod_name) - starting to follow its logs automatically"
        
        # Try to follow logs with retries
        for attempt in 1..10 {
            let result = (kubectl logs $pod_name --follow --timestamps=true | complete)
            if $result.exit_code == 0 {
                # Successfully got logs, process them
                $result.stdout | lines | each { |pod_line|
                    if ($pod_line | str trim | str length) > 0 {
                        print $"🐳 [($pod_name)] ($pod_line)"
                    }
                }
                break
            } else {
                if $attempt == 1 {
                    print $"⏳ Pod ($pod_name) not ready for logs yet, will retry..."
                }
                sleep 3sec
            }
        }
    }
    
    # Build tail command for the files that exist
    mut tail_files = []
    if $gitlab_exists {
        $tail_files = ($tail_files | append $gitlab_runner_log)
    }
    if $step_exists {
        $tail_files = ($tail_files | append $step_runner_log)
    }
    
    # Use a simple approach: tail the files and process each line
    if ($tail_files | length) > 0 {
        ^tail -f ...$tail_files | lines | each { |line|
            # Add emoji prefix based on which log file this likely came from
            let prefixed_line = if ($line | str contains "gitlab-runner") or ($gitlab_exists and not $step_exists) {
                $"🦊 [gitlab-runner] ($line)"
            } else if ($line | str contains "step-runner") or ($step_exists and not $gitlab_exists) {
                $"🏃 [step-runner] ($line)"
            } else {
                # Try to guess based on content
                if ($line | str contains "Updating job") or ($line | str contains "Submitting job") {
                    $"🦊 [gitlab-runner] ($line)"
                } else {
                    $"🏃 [step-runner] ($line)"
                }
            }
            
            print $prefixed_line
            
            # Extract pod names and check them - be more specific about what constitutes a pod name
            # Look for actual pod references in logs, not just any string that matches the pattern
            let pod_line_indicators = [
                "Created pod:"
                "Pod default/"
                "pod default/"
                "Waiting for pod"
                "Executing steps in pod"
                "default/"
            ]
            
            # Only look for pod names in lines that actually reference pods
            let has_pod_reference = ($pod_line_indicators | any { |indicator| $line | str contains $indicator })
            
            if $has_pod_reference {
                # Extract pod names from pod-specific log lines - use simpler, more flexible patterns
                let default_pods = ($line | parse --regex 'default/([a-z0-9-]+)' | get capture0? | default [])
                
                # Filter to reasonable pod names (longer than 10 chars, contains dashes)
                let valid_pods = ($default_pods | where ($it | str length) > 10 and ($it | str contains "-"))
                
                for pod in $valid_pods {
                    # Check if we've already seen this pod by looking for a marker file
                    let pod_marker = $"/tmp/follow_logs_seen_($pod)"
                    
                    if not ($pod_marker | path exists) {
                        # Create marker file to track that we've seen this pod
                        "" | save $pod_marker
                        
                        # Start following pod logs - this will block until the pod stops
                        start_following_pod $pod
                    }
                }
            }
        }
    }
}