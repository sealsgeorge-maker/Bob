package machine

import "time"

var provisionRetryInterval = time.Second
var machineDeadInterval = 20 * time.Minute
var removeRetryInterval = 30 * time.Second
var removeRetryTries = 3

// finalizeRemovalMaxAttempts bounds the retry loop so a machine that
// can never be removed (e.g. permanent driver-side rejection) stops
// pinning a goroutine and an IdleCount slot. Set well above
// removeRetryTries so the stuck-on-removing metric fires first.
var finalizeRemovalMaxAttempts = 30
var machineCanConnectCommandTimeout = 1 * time.Hour
var machineCreateCommandTimeout = 1 * time.Hour
var machineCredentialsCommandTimeout = 1 * time.Hour
var machineExistCommandTimeout = 1 * time.Hour
var machineRemoveCommandTimeout = 1 * time.Hour
var machineStopCommandTimeout = 1 * time.Minute
