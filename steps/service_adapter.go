package steps

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"strings"

	"google.golang.org/protobuf/proto"
)

// ServiceAdapter adapts a gRPC service implementation to the generic Handle interface
// It uses reflection to dispatch method calls without switch statements
type ServiceAdapter struct {
	serviceName              string
	fullyQualifiedName       string // e.g., "gitlab.job_creation.v1.JobCreation"
	serviceImpl              interface{}
	methodMap                map[string]reflect.Method
	requestTypeMap           map[string]reflect.Type
	responseTypeMap          map[string]reflect.Type
}

// NewServiceAdapter creates an adapter for a gRPC service implementation
// The serviceImpl should be a type that implements a generated *Server interface
func NewServiceAdapter(serviceName string, serviceImpl interface{}) (*ServiceAdapter, error) {
	adapter := &ServiceAdapter{
		serviceName:     serviceName,
		serviceImpl:     serviceImpl,
		methodMap:       make(map[string]reflect.Method),
		requestTypeMap:  make(map[string]reflect.Type),
		responseTypeMap: make(map[string]reflect.Type),
	}

	if err := adapter.introspect(); err != nil {
		return nil, fmt.Errorf("introspecting service: %w", err)
	}

	log.Printf("ServiceAdapter: initialized for %s with %d methods", serviceName, len(adapter.methodMap))
	return adapter, nil
}

// introspect uses reflection to discover service methods and their types
func (a *ServiceAdapter) introspect() error {
	implType := reflect.TypeOf(a.serviceImpl)

	// Iterate through all methods of the service implementation
	for i := 0; i < implType.NumMethod(); i++ {
		method := implType.Method(i)
		methodType := method.Type

		// Skip methods that don't match gRPC service signature:
		// func(ctx context.Context, req *RequestType) (*ResponseType, error)
		if methodType.NumIn() != 3 || methodType.NumOut() != 2 {
			continue
		}

		// Check if first param is context.Context
		if methodType.In(1).String() != "context.Context" {
			continue
		}

		// Check if second param is a proto message pointer
		reqType := methodType.In(2)
		if reqType.Kind() != reflect.Ptr {
			continue
		}

		// Check if first return is a proto message pointer
		respType := methodType.Out(0)
		if respType.Kind() != reflect.Ptr {
			continue
		}

		// Check if second return is error
		if !methodType.Out(1).Implements(reflect.TypeOf((*error)(nil)).Elem()) {
			continue
		}

		// Verify the request and response types implement proto.Message
		reqElem := reqType.Elem()
		respElem := respType.Elem()

		// Create zero values to check interface implementation
		reqZero := reflect.New(reqElem).Interface()
		respZero := reflect.New(respElem).Interface()

		if _, ok := reqZero.(proto.Message); !ok {
			continue
		}
		if _, ok := respZero.(proto.Message); !ok {
			continue
		}

		// Build full method name from proto package and service name
		// Extract proto package from request message
		reqMsg := reqZero.(proto.Message)
		descriptor := reqMsg.ProtoReflect().Descriptor()
		fullName := string(descriptor.FullName())

		// Extract package and message name
		// e.g., "gitlab.job_creation.v1.CreateJobsRequest" -> "gitlab.job_creation.v1"
		parts := strings.Split(fullName, ".")
		if len(parts) < 2 {
			continue
		}
		pkgName := strings.Join(parts[:len(parts)-1], ".")

		// Extract service name from package
		// e.g., "gitlab.job_creation.v1" -> "JobCreation"
		serviceName := extractServiceName(a.serviceName)

		// Build full method name: /gitlab.job_creation.v1.JobCreation/CreateJobs
		fullMethodName := fmt.Sprintf("/%s.%s/%s", pkgName, serviceName, method.Name)

		// Store the fully qualified service name from the first method we find
		if a.fullyQualifiedName == "" {
			a.fullyQualifiedName = fmt.Sprintf("%s.%s", pkgName, serviceName)
		}

		// Store the method and types
		a.methodMap[fullMethodName] = method
		a.requestTypeMap[fullMethodName] = reqType
		a.responseTypeMap[fullMethodName] = respType

		log.Printf("ServiceAdapter: registered method %s -> %s(%s) (%s, error)",
			fullMethodName, method.Name, reqType, respType)
	}

	if len(a.methodMap) == 0 {
		return fmt.Errorf("no gRPC methods found on service implementation")
	}

	log.Printf("ServiceAdapter: fully qualified service name: %s", a.fullyQualifiedName)
	return nil
}

// extractServiceName extracts the service name from various formats
// e.g., "job_creation" -> "JobCreation", "signing" -> "Signing"
func extractServiceName(name string) string {
	// Handle underscore-separated names
	parts := strings.Split(name, "_")
	result := ""
	for _, part := range parts {
		if len(part) > 0 {
			result += strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return result
}

// Handle processes a service request using reflection to dispatch to the correct method
func (a *ServiceAdapter) Handle(method string, payload []byte, metadata map[string]string) ([]byte, error) {
	log.Printf("ServiceAdapter[%s]: handling method=%s", a.serviceName, method)

	// Check if this is a reflection request first
	return HandleReflectionOrForward(method, payload, metadata, a.fullyQualifiedName, a.handleBusinessMethod)
}

// handleBusinessMethod dispatches to the actual service method using reflection
func (a *ServiceAdapter) handleBusinessMethod(method string, payload []byte, metadata map[string]string) ([]byte, error) {
	// Look up the method
	reflectMethod, ok := a.methodMap[method]
	if !ok {
		return nil, fmt.Errorf("method not found: %s (available: %v)", method, a.getMethodNames())
	}

	reqType := a.requestTypeMap[method]

	// Create request message instance
	req := reflect.New(reqType.Elem()).Interface().(proto.Message)

	// Unmarshal payload into request
	if err := proto.Unmarshal(payload, req); err != nil {
		return nil, fmt.Errorf("unmarshaling request: %w", err)
	}

	log.Printf("ServiceAdapter[%s]: calling %s with request type %T", a.serviceName, reflectMethod.Name, req)

	// Call the method: func(ctx context.Context, req *RequestType) (*ResponseType, error)
	ctx := context.Background()
	implValue := reflect.ValueOf(a.serviceImpl)

	results := reflectMethod.Func.Call([]reflect.Value{
		implValue,
		reflect.ValueOf(ctx),
		reflect.ValueOf(req),
	})

	// Extract results: [*ResponseType, error]
	respValue := results[0]
	errValue := results[1]

	// Check for error
	if !errValue.IsNil() {
		err := errValue.Interface().(error)
		return nil, fmt.Errorf("method %s returned error: %w", reflectMethod.Name, err)
	}

	// Marshal response
	resp := respValue.Interface().(proto.Message)
	respBytes, err := proto.Marshal(resp)
	if err != nil {
		return nil, fmt.Errorf("marshaling response: %w", err)
	}

	log.Printf("ServiceAdapter[%s]: %s returned response of %d bytes", a.serviceName, reflectMethod.Name, len(respBytes))
	return respBytes, nil
}

// getMethodNames returns a list of registered method names for debugging
func (a *ServiceAdapter) getMethodNames() []string {
	names := make([]string, 0, len(a.methodMap))
	for name := range a.methodMap {
		names = append(names, name)
	}
	return names
}

// GetFullyQualifiedServiceName returns the fully qualified service name
// e.g., "gitlab.job_creation.v1.JobCreation"
func (a *ServiceAdapter) GetFullyQualifiedServiceName() string {
	return a.fullyQualifiedName
}
