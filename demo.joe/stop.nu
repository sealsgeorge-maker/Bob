#!/usr/bin/env nu

# Stop both gitlab-runner and step-runner services, and cleanup plugins
def main [] {
    print "Stopping gitlab-runner..."
    
    let gitlab_pid_file = "demo.joe/gitlab-runner.pid"
    
    # Stop gitlab-runner
    if ($gitlab_pid_file | path exists) {
        let pid = (open $gitlab_pid_file | str trim | into int)
        print $"Looking for gitlab-runner process with PID ($pid)..."
        
        let running_processes = (ps | where pid == $pid)
        if ($running_processes | length) > 0 {
            print $"Stopping gitlab-runner process with PID ($pid)..."
            try {
                kill $pid
                sleep 2sec
                
                let still_running = (ps | where pid == $pid | length)
                if $still_running > 0 {
                    print "Process didn't respond to SIGTERM, sending SIGKILL..."
                    kill -9 $pid
                }
                
                print "gitlab-runner stopped successfully."
            } catch {
                print $"Failed to stop process with PID ($pid). It may have already exited."
            }
        } else {
            print $"Process with PID ($pid) is not running."
        }
        
        rm $gitlab_pid_file
        print "gitlab-runner PID file removed."
    } else {
        print "No gitlab-runner PID file found."
    }
    
    print "Stopping step-runner..."
    
    let step_pid_file = "demo.joe/step-runner.pid"
    
    # Stop step-runner
    if ($step_pid_file | path exists) {
        let pid = (open $step_pid_file | str trim | into int)
        print $"Looking for step-runner process with PID ($pid)..."
        
        let running_processes = (ps | where pid == $pid)
        if ($running_processes | length) > 0 {
            print $"Stopping step-runner process with PID ($pid)..."
            try {
                kill $pid
                sleep 2sec
                
                let still_running = (ps | where pid == $pid | length)
                if $still_running > 0 {
                    print "Process didn't respond to SIGTERM, sending SIGKILL..."
                    kill -9 $pid
                }
                
                print "step-runner stopped successfully."
            } catch {
                print $"Failed to stop process with PID ($pid). It may have already exited."
            }
        } else {
            print $"Process with PID ($pid) is not running."
        }
        
        rm $step_pid_file
        print "step-runner PID file removed."
    } else {
        print "No step-runner PID file found."
    }
    
    print "Cleaning up plugins..."
    try {
        killall kubernetes-executor-step
        print "Plugin cleanup completed."
    } catch {
        print "No plugin processes found or killall failed."
    }
    
    print "Cleaning up Docker system..."
    try {
        docker system prune -a --force
        print "Docker system cleanup completed."
    } catch {
        print "Docker cleanup failed or docker not available."
    }
    
    print "All services stopped and cleanup completed!"
}