#!/usr/bin/env nu

# Stop the gitlab-runner process using stored PID
def main [] {
    let pid_file = "demo.joe/gitlab-runner.pid"
    
    # Check if PID file exists
    if not ($pid_file | path exists) {
        print "No PID file found. gitlab-runner may not be running."
        return
    }
    
    # Read PID from file
    let pid = (open $pid_file | str trim | into int)
    
    print $"Looking for gitlab-runner process with PID ($pid)..."
    
    # Check if process is running
    let running_processes = (ps | where pid == $pid)
    if ($running_processes | length) == 0 {
        print $"Process with PID ($pid) is not running."
        rm $pid_file
        return
    }
    
    print $"Stopping gitlab-runner process with PID ($pid)..."
    
    # Try graceful shutdown first (SIGTERM)
    try {
        kill $pid
        sleep 2sec
        
        # Check if process is still running
        let still_running = (ps | where pid == $pid | length)
        if $still_running > 0 {
            print "Process didn't respond to SIGTERM, sending SIGKILL..."
            kill -9 $pid
        }
        
        print "gitlab-runner stopped successfully."
    } catch {
        print $"Failed to stop process with PID ($pid). It may have already exited."
    }
    
    # Clean up PID file
    rm $pid_file
    print "PID file removed."
}