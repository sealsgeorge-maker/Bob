#!/usr/bin/env nu

# Release Step-Runner Plugin from Debug Wait
# This script finds the step-runner plugin process and sends SIGUSR1 to proceed with proxy connection

def main [] {
    print "🚀 Looking for step-runner plugin process..."
    
    # Try to find PID from PID file first
    let pid_file = "/tmp/step-runner-plugin.pid"
    
    let pid = if ($pid_file | path exists) {
        print $"📁 Found PID file: ($pid_file)"
        let content = (open $pid_file | str trim)
        print $"📋 PID from file: ($content)"
        $content | into int
    } else {
        print "⚠️  PID file not found, searching for process..."
        
        # Search for the plugin process by name
        let processes = (ps | where name =~ "plugin" and command =~ "hello-kubernetes-executor-step")
        
        if ($processes | length) == 0 {
            print "❌ No step-runner plugin process found!"
            print "   Make sure the plugin is running and waiting for signal"
            exit 1
        }
        
        if ($processes | length) > 1 {
            print "⚠️  Multiple plugin processes found:"
            $processes | select pid name command | table
            print "   Using the first one..."
        }
        
        let first_process = ($processes | first)
        print $"🔍 Found process: PID ($first_process.pid) - ($first_process.name)"
        $first_process.pid
    }
    
    # Verify the process exists
    let process_check = (ps | where pid == $pid)
    if ($process_check | length) == 0 {
        print $"❌ Process with PID ($pid) not found!"
        exit 1
    }
    
    let process = ($process_check | first)
    print $"✅ Found target process:"
    print $"   PID: ($process.pid)"
    print $"   Name: ($process.name)"
    print $"   Command: ($process.command)"
    
    # Send SIGUSR1 signal
    print $"📡 Sending SIGUSR1 signal to PID ($pid)..."
    
    try {
        kill -s USR1 $pid
        print "✅ Signal sent successfully!"
        print "🎯 The plugin should now proceed with proxy connection"
        print "📊 Monitor the logs to see what happens next"
    } catch {
        print $"❌ Failed to send signal to PID ($pid)"
        print "   Make sure you have permission to signal the process"
        exit 1
    }
    
    # Clean up PID file
    if ($pid_file | path exists) {
        rm $pid_file
        print $"🧹 Cleaned up PID file: ($pid_file)"
    }
    
    print ""
    print "🔍 Next steps:"
    print "1. Watch the plugin logs for proxy connection attempt"
    print "2. Monitor pod logs for service shutdown behavior"
    print "3. Check node logs for container termination reasons"
}