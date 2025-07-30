#!/usr/bin/env nu

# Start both step-runner and gitlab-runner services
def main [] {
    print "Starting step-runner..."
    
    let step_pid_file = "demo.joe/step-runner.pid"
    
    # Check if step-runner is already running
    if ($step_pid_file | path exists) {
        let existing_pid = (open $step_pid_file | str trim)
        try {
            ps | where pid == ($existing_pid | into int) | length
            if $in > 0 {
                print $"step-runner is already running with PID ($existing_pid)"
            }
        } catch {
            # PID file exists but process is not running, remove stale PID file
            rm $step_pid_file
        }
    }
    
    if not ($step_pid_file | path exists) {
        # Start step-runner
        cd resources/step-runner
        let log_file = "../../demo.joe/step-runner.log"
        let result = (bash -c $"./step-runner serve > ($log_file) 2>&1 & echo $!" | str trim)
        let pid = ($result | into int)
        cd ../..
        $pid | save $step_pid_file
        print $"step-runner started with PID ($pid)"
    }
    
    print "Starting gitlab-runner..."
    
    let gitlab_pid_file = "demo.joe/gitlab-runner.pid"
    
    # Check if gitlab-runner is already running
    if ($gitlab_pid_file | path exists) {
        let existing_pid = (open $gitlab_pid_file | str trim)
        try {
            ps | where pid == ($existing_pid | into int) | length
            if $in > 0 {
                print $"gitlab-runner is already running with PID ($existing_pid)"
                return
            }
        } catch {
            # PID file exists but process is not running, remove stale PID file
            rm $gitlab_pid_file
        }
    }
    
    if not ($gitlab_pid_file | path exists) {
        # Start gitlab-runner
        let log_file = "demo.joe/gitlab-runner.log"
        let result = (bash -c $"./gitlab-runner run > ($log_file) 2>&1 & echo $!" | str trim)
        let pid = ($result | into int)
        $pid | save $gitlab_pid_file
        print $"gitlab-runner started with PID ($pid)"
    }
    
    print "Both services started successfully!"
}