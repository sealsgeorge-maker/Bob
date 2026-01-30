package steps

import (
	"fmt"
	"log"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	// Import generated proto packages to trigger auto-registration
	_ "gitlab.com/gitlab-org/gitlab-runner/proto/platform/job_creation/v1"
	_ "gitlab.com/gitlab-org/gitlab-runner/proto/platform/signing/v1"
)

// ReflectionHandler provides gRPC reflection support for services
type ReflectionHandler struct {
	serviceNames []string
}

// NewReflectionHandler creates a reflection handler for the given service names
func NewReflectionHandler(serviceNames []string) *ReflectionHandler {
	// Note: Proto files are now auto-registered by the generated code
	// No need to manually register descriptors anymore
	return &ReflectionHandler{
		serviceNames: serviceNames,
	}
}

// HandleReflectionRequest processes a gRPC reflection request
func (h *ReflectionHandler) HandleReflectionRequest(payload []byte) ([]byte, error) {
	log.Printf("ReflectionHandler: processing reflection request, payload_size=%d", len(payload))

	// Parse the reflection request
	req := &grpc_reflection_v1.ServerReflectionRequest{}
	if err := proto.Unmarshal(payload, req); err != nil {
		log.Printf("ReflectionHandler: error unmarshaling request: %v", err)
		return nil, fmt.Errorf("unmarshaling reflection request: %w", err)
	}

	log.Printf("ReflectionHandler: request type: %T", req.MessageRequest)

	// Create a reflection client to handle the request
	resp, err := h.processReflectionRequest(req)
	if err != nil {
		log.Printf("ReflectionHandler: error processing request: %v", err)
		return nil, err
	}

	// Marshal the response
	data, err := proto.Marshal(resp)
	if err != nil {
		log.Printf("ReflectionHandler: error marshaling response: %v", err)
		return nil, fmt.Errorf("marshaling reflection response: %w", err)
	}

	log.Printf("ReflectionHandler: returning response, size=%d", len(data))
	return data, nil
}

// processReflectionRequest handles different types of reflection requests
func (h *ReflectionHandler) processReflectionRequest(req *grpc_reflection_v1.ServerReflectionRequest) (*grpc_reflection_v1.ServerReflectionResponse, error) {
	resp := &grpc_reflection_v1.ServerReflectionResponse{
		ValidHost:       req.Host,
		OriginalRequest: req,
	}

	switch mr := req.MessageRequest.(type) {
	case *grpc_reflection_v1.ServerReflectionRequest_ListServices:
		// Return list of services
		services := []*grpc_reflection_v1.ServiceResponse{}
		for _, name := range h.serviceNames {
			services = append(services, &grpc_reflection_v1.ServiceResponse{
				Name: name,
			})
		}
		resp.MessageResponse = &grpc_reflection_v1.ServerReflectionResponse_ListServicesResponse{
			ListServicesResponse: &grpc_reflection_v1.ListServiceResponse{
				Service: services,
			},
		}

	case *grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol:
		// Return file descriptor containing the symbol
		symbol := mr.FileContainingSymbol
		log.Printf("ReflectionHandler: looking up symbol: %s", symbol)

		fd, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(symbol))
		if err != nil {
			log.Printf("ReflectionHandler: error finding symbol %q: %v", symbol, err)
			resp.MessageResponse = &grpc_reflection_v1.ServerReflectionResponse_ErrorResponse{
				ErrorResponse: &grpc_reflection_v1.ErrorResponse{
					ErrorCode:    int32(codes.NotFound),
					ErrorMessage: fmt.Sprintf("symbol not found: %s", symbol),
				},
			}
		} else {
			fileDesc := fd.ParentFile()
			fdProto := protodesc.ToFileDescriptorProto(fileDesc)
			log.Printf("ReflectionHandler: found file descriptor for %q: name=%s, package=%s, messages=%d, services=%d",
				symbol, fdProto.GetName(), fdProto.GetPackage(), len(fdProto.MessageType), len(fdProto.Service))
			fdBytes := marshalFileDescriptor(fdProto)
			log.Printf("ReflectionHandler: marshaled descriptor size: %d bytes", len(fdBytes))
			resp.MessageResponse = &grpc_reflection_v1.ServerReflectionResponse_FileDescriptorResponse{
				FileDescriptorResponse: &grpc_reflection_v1.FileDescriptorResponse{
					FileDescriptorProto: [][]byte{fdBytes},
				},
			}
		}

	case *grpc_reflection_v1.ServerReflectionRequest_FileByFilename:
		// Return file descriptor by filename
		filename := mr.FileByFilename
		log.Printf("ReflectionHandler: looking up file: %s", filename)

		fd, err := protoregistry.GlobalFiles.FindFileByPath(filename)
		if err != nil {
			resp.MessageResponse = &grpc_reflection_v1.ServerReflectionResponse_ErrorResponse{
				ErrorResponse: &grpc_reflection_v1.ErrorResponse{
					ErrorCode:    int32(codes.NotFound),
					ErrorMessage: fmt.Sprintf("file not found: %s", filename),
				},
			}
		} else {
			fdProto := protodesc.ToFileDescriptorProto(fd)
			resp.MessageResponse = &grpc_reflection_v1.ServerReflectionResponse_FileDescriptorResponse{
				FileDescriptorResponse: &grpc_reflection_v1.FileDescriptorResponse{
					FileDescriptorProto: [][]byte{marshalFileDescriptor(fdProto)},
				},
			}
		}

	default:
		resp.MessageResponse = &grpc_reflection_v1.ServerReflectionResponse_ErrorResponse{
			ErrorResponse: &grpc_reflection_v1.ErrorResponse{
				ErrorCode:    int32(codes.Unimplemented),
				ErrorMessage: "reflection request type not implemented",
			},
		}
	}

	return resp, nil
}

// marshalFileDescriptor marshals a file descriptor proto
func marshalFileDescriptor(fd *descriptorpb.FileDescriptorProto) []byte {
	data, err := proto.Marshal(fd)
	if err != nil {
		log.Printf("ReflectionHandler: error marshaling file descriptor: %v", err)
		return nil
	}
	return data
}

// ReflectionStreamHandler handles streaming reflection requests
type ReflectionStreamHandler struct {
	handler *ReflectionHandler
}

// NewReflectionStreamHandler creates a streaming handler
func NewReflectionStreamHandler(serviceNames []string) *ReflectionStreamHandler {
	return &ReflectionStreamHandler{
		handler: NewReflectionHandler(serviceNames),
	}
}

// HandleStream processes a streaming reflection request/response
// This is a simplified handler that processes one request at a time
func (h *ReflectionStreamHandler) HandleStream(payload []byte) ([]byte, error) {
	// For streaming reflection, we need to handle the stream frame format
	// The payload should be a ServerReflectionRequest message
	return h.handler.HandleReflectionRequest(payload)
}

// isReflectionMethod checks if a method is a reflection method
func isReflectionMethod(method string) bool {
	return method == "/grpc.reflection.v1.ServerReflection/ServerReflectionInfo" ||
		method == "/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo"
}

// HandleReflectionOrForward checks if the request is for reflection and handles it,
// otherwise calls the provided handler
func HandleReflectionOrForward(method string, payload []byte, metadata map[string]string, fullyQualifiedServiceName string, forward func(string, []byte, map[string]string) ([]byte, error)) ([]byte, error) {
	log.Printf("HandleReflectionOrForward: checking method=%q, isReflection=%v", method, isReflectionMethod(method))

	if isReflectionMethod(method) {
		log.Printf("HandleReflectionOrForward: handling as reflection request for service=%s", fullyQualifiedServiceName)
		// Create reflection handler with the fully qualified service name
		handler := NewReflectionStreamHandler([]string{fullyQualifiedServiceName})
		return handler.HandleStream(payload)
	}

	// Not a reflection request, forward to actual handler
	log.Printf("HandleReflectionOrForward: forwarding to business handler")
	return forward(method, payload, metadata)
}
