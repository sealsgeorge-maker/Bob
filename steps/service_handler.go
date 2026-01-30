package steps

import (
	"context"
	"fmt"
	"io"
	"log"
	"sync"

	"gitlab.com/gitlab-org/step-runner/proto"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ServiceHandler is the interface for handling platform service requests
type ServiceHandler interface {
	Handle(method string, payload []byte, metadata map[string]string) ([]byte, error)
	GetFullyQualifiedServiceName() string
}

// ServiceCallHandler receives ServiceRequest messages from Step Runner
// and routes them to appropriate service handlers
type ServiceCallHandler struct {
	stream           proto.StepRunner_HandleServiceCallsClient
	handlers         map[string]ServiceHandler
	serviceNameMap   map[string]string // maps short names to fully qualified names
	mu               sync.RWMutex
}

// NewServiceCallHandler creates a new service call handler
func NewServiceCallHandler(stream proto.StepRunner_HandleServiceCallsClient) *ServiceCallHandler {
	return &ServiceCallHandler{
		stream:         stream,
		handlers:       make(map[string]ServiceHandler),
		serviceNameMap: make(map[string]string),
	}
}

// RegisterHandler registers a handler for a specific service
func (h *ServiceCallHandler) RegisterHandler(serviceName string, handler ServiceHandler) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.handlers[serviceName] = handler

	// Build service name registry for reflection
	fqName := handler.GetFullyQualifiedServiceName()
	h.serviceNameMap[serviceName] = fqName

	log.Printf("ServiceCallHandler: registered handler for service %q (fully qualified: %q)", serviceName, fqName)
}

// GetFullyQualifiedServiceName returns the fully qualified service name for a short name
func (h *ServiceCallHandler) GetFullyQualifiedServiceName(serviceName string) (string, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	fqName, exists := h.serviceNameMap[serviceName]
	return fqName, exists
}

// Start begins processing ServiceRequest messages from the stream
func (h *ServiceCallHandler) Start(ctx context.Context) error {
	log.Println("ServiceCallHandler: starting to receive requests")

	for {
		// Receive ServiceRequest from Step Runner (blocks until message arrives)
		// The stream.Recv() will return an error if the context is cancelled
		request, err := h.stream.Recv()
		if err != nil {
			if err == io.EOF {
				log.Println("ServiceCallHandler: stream closed (EOF)")
				return nil
			}
			// Check if this is a normal cancellation (job finished)
			if st, ok := status.FromError(err); ok && st.Code() == codes.Canceled {
				log.Println("ServiceCallHandler: stream closed (context canceled)")
				return nil
			}
			log.Printf("ServiceCallHandler: error receiving request: %v", err)
			return fmt.Errorf("receiving request: %w", err)
		}

		// Handle request asynchronously
		go h.handleRequest(request)
	}
}

// handleRequest processes a single ServiceRequest
func (h *ServiceCallHandler) handleRequest(request *proto.ServiceRequest) {
	log.Printf("ServiceCallHandler: received request %s for service %s, method %s",
		request.RequestId, request.ServiceName, request.Method)

	// Find handler for this service
	h.mu.RLock()
	handler, exists := h.handlers[request.ServiceName]
	h.mu.RUnlock()

	var response *proto.ServiceResponse

	if !exists {
		log.Printf("ServiceCallHandler: no handler for service %q", request.ServiceName)
		response = &proto.ServiceResponse{
			RequestId: request.RequestId,
			Result: &proto.ServiceResponse_Error{
				Error: &proto.ServiceError{
					Code:    404,
					Message: fmt.Sprintf("no handler for service %q", request.ServiceName),
				},
			},
		}
	} else {
		// Call the handler
		payload, err := handler.Handle(request.Method, request.Payload, request.Metadata)
		if err != nil {
			log.Printf("ServiceCallHandler: handler error for request %s: %v", request.RequestId, err)
			response = &proto.ServiceResponse{
				RequestId: request.RequestId,
				Result: &proto.ServiceResponse_Error{
					Error: &proto.ServiceError{
						Code:    500,
						Message: err.Error(),
					},
				},
			}
		} else {
			log.Printf("ServiceCallHandler: handler success for request %s, response size: %d", request.RequestId, len(payload))
			response = &proto.ServiceResponse{
				RequestId: request.RequestId,
				Result: &proto.ServiceResponse_Payload{
					Payload: payload,
				},
			}
		}
	}

	// Send response back to Step Runner
	if err := h.stream.Send(response); err != nil {
		log.Printf("ServiceCallHandler: error sending response for request %s: %v", request.RequestId, err)
	} else {
		log.Printf("ServiceCallHandler: sent response for request %s", request.RequestId)
	}
}
