#!/usr/bin/env nu

# Build and run the step-runner with serve argument in background
def main [] {
    let pid_file = "demo.joe/step-runner.pid"
    
    # Check if already running
    if ($pid_file | path exists) {
        let existing_pid = (open $pid_file | str trim)
        try {
            ps | where pid == ($existing_pid | into int) | length
            if $in > 0 {
                print $"step-runner is already running with PID ($existing_pid)"
                return
            }
        } catch {
            # PID file exists but process is not running, remove stale PID file
            rm $pid_file
        }
    }
    
    print "Building step-runner..."
    
    # Build the step-runner
    cd resources/step-runner
    go build -o step-runner .
    
    print "Starting step-runner with serve argument in background..."
    
    # Start the process in background using bash, redirecting to log file
    let log_file = "../../demo.joe/step-runner.log"
    let result = (bash -c $"./step-runner serve > ($log_file) 2>&1 & echo $!" | str trim)
    let pid = ($result | into int)
    
    # Store PID in file
    cd ../..
    $pid | save $pid_file
    
    print $"step-runner started with PID ($pid)"
    print $"PID stored in ($pid_file)"
}