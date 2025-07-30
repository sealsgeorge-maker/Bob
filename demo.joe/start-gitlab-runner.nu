#!/usr/bin/env nu

# Build and run gitlab-runner with run argument in background
def main [] {
    let pid_file = "demo.joe/gitlab-runner.pid"
    
    # Check if already running
    if ($pid_file | path exists) {
        let existing_pid = (open $pid_file | str trim)
        try {
            ps | where pid == ($existing_pid | into int) | length
            if $in > 0 {
                print $"gitlab-runner is already running with PID ($existing_pid)"
                return
            }
        } catch {
            # PID file exists but process is not running, remove stale PID file
            rm $pid_file
        }
    }
    
    print "Building gitlab-runner..."
    
    # Build gitlab-runner in the main project directory
    go build -o gitlab-runner .
    
    print "Starting gitlab-runner with run argument in background..."
    
    # Start the process in background using bash, redirecting to log file
    let log_file = "demo.joe/gitlab-runner.log"
    let result = (bash -c $"./gitlab-runner run > ($log_file) 2>&1 & echo $!" | str trim)
    let pid = ($result | into int)
    
    # Store PID in file
    $pid | save $pid_file
    
    print $"gitlab-runner started with PID ($pid)"
    print $"PID stored in ($pid_file)"
}