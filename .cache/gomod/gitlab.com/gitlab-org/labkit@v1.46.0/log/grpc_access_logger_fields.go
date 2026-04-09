package log

// GrpcAccessLogField is used to select which fields are recorded in the access log.
type GrpcAccessLogField uint16

// GrpcAccessLogField defines bit flags for configuring which fields to include in gRPC access logs.
// Combine multiple fields using bitwise OR: logConfig := GrpcCorrelationID | GrpcService | GrpcStatus.
// Check if field is enabled using AND: if logConfig & GrpcService != 0 { ... }.
const (
	// GrpcCorrelationID field adds the correlation ID to the log. This is useful for tracing requests across services.
	GrpcCorrelationID GrpcAccessLogField = 1 << iota
	// GrpcSystem field indicates the system that is generating the log, in this case, "grpc".
	GrpcSystem
	// GrpcService field logs the full name of the gRPC service being called.
	GrpcService
	// GrpcMethod field logs the name of the gRPC method being invoked.
	GrpcMethod
	// GrpcStatus field logs the status code of the gRPC response.
	GrpcStatus
	// GrpcPeerAddress field logs the address of the client that is making the request.
	GrpcPeerAddress
	// GrpcRequestDuration field logs the time it took to process the request.
	GrpcRequestDuration
	// GrpcRemoteIP field logs the remote IP address of the client.
	GrpcRemoteIP
	// GrpcRequestSize field logs the size of the request payload in bytes.
	GrpcRequestSize
)

// Default to only labkit-specific fields, let middleware handle standard gRPC fields.
const defaultGrpcEnabledFields = GrpcCorrelationID | GrpcSystem | GrpcRemoteIP | GrpcRequestSize
