package steps

import (
	"fmt"
	"log"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

var (
	// registerOnce ensures descriptors are registered only once
	registerOnce sync.Once
)

// ReflectionHandler provides gRPC reflection support for mock services
type ReflectionHandler struct {
	serviceNames []string
}

// NewReflectionHandler creates a reflection handler for the given service names
func NewReflectionHandler(serviceNames []string) *ReflectionHandler {
	// Register file descriptors only once (global registry is shared)
	registerOnce.Do(func() {
		// Register file descriptors for our mock services
		for _, serviceName := range serviceNames {
			registerMockServiceDescriptor(serviceName)
		}
	})

	return &ReflectionHandler{
		serviceNames: serviceNames,
	}
}

// registerMockServiceDescriptor registers a mock file descriptor for a service
func registerMockServiceDescriptor(serviceName string) {
	var fileDesc *descriptorpb.FileDescriptorProto

	switch serviceName {
	case "gitlab.job_creation.v1.JobCreation":
		fileDesc = createJobCreationDescriptor()
	case "gitlab.signing.v1.Signing":
		fileDesc = createSigningDescriptor()
	default:
		log.Printf("ReflectionHandler: unknown service %s, skipping descriptor registration", serviceName)
		return
	}

	// Convert to proto file descriptor
	fd, err := protodesc.NewFile(fileDesc, protoregistry.GlobalFiles)
	if err != nil {
		log.Printf("ReflectionHandler: error creating file descriptor for %s: %v", serviceName, err)
		return
	}

	// Register in global registry
	err = protoregistry.GlobalFiles.RegisterFile(fd)
	if err != nil {
		// Might already be registered, which is fine
		log.Printf("ReflectionHandler: note: %v", err)
	}
}

// createJobCreationDescriptor creates a file descriptor for the job_creation service
func createJobCreationDescriptor() *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:    proto.String("job_creation.proto"),
		Package: proto.String("gitlab.job_creation.v1"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("CreateJobsRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("name"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
			{
				Name: proto.String("CreateJobsResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("jobs"),
						Number:   proto.Int32(1),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".gitlab.job_creation.v1.Job"),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					},
				},
			},
			{
				Name: proto.String("GetJobRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("id"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
			{
				Name: proto.String("GetJobResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     proto.String("job"),
						Number:   proto.Int32(1),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
						TypeName: proto.String(".gitlab.job_creation.v1.Job"),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
			{
				Name: proto.String("Job"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("id"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("status"),
						Number: proto.Int32(2),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("name"),
						Number: proto.Int32(3),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{
			{
				Name: proto.String("JobCreation"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("CreateJobs"),
						InputType:  proto.String(".gitlab.job_creation.v1.CreateJobsRequest"),
						OutputType: proto.String(".gitlab.job_creation.v1.CreateJobsResponse"),
					},
					{
						Name:       proto.String("GetJob"),
						InputType:  proto.String(".gitlab.job_creation.v1.GetJobRequest"),
						OutputType: proto.String(".gitlab.job_creation.v1.GetJobResponse"),
					},
				},
			},
		},
	}
}

// createSigningDescriptor creates a file descriptor for the signing service
func createSigningDescriptor() *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:    proto.String("signing.proto"),
		Package: proto.String("gitlab.signing.v1"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("SignArtifactRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("artifact_path"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("signing_key"),
						Number: proto.Int32(2),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
			{
				Name: proto.String("SignArtifactResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("signature"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("algorithm"),
						Number: proto.Int32(2),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("success"),
						Number: proto.Int32(3),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
			{
				Name: proto.String("VerifySignatureRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("artifact_path"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("signature"),
						Number: proto.Int32(2),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
			{
				Name: proto.String("VerifySignatureResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:   proto.String("valid"),
						Number: proto.Int32(1),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
					{
						Name:   proto.String("message"),
						Number: proto.Int32(2),
						Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
						Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					},
				},
			},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{
			{
				Name: proto.String("Signing"),
				Method: []*descriptorpb.MethodDescriptorProto{
					{
						Name:       proto.String("SignArtifact"),
						InputType:  proto.String(".gitlab.signing.v1.SignArtifactRequest"),
						OutputType: proto.String(".gitlab.signing.v1.SignArtifactResponse"),
					},
					{
						Name:       proto.String("VerifySignature"),
						InputType:  proto.String(".gitlab.signing.v1.VerifySignatureRequest"),
						OutputType: proto.String(".gitlab.signing.v1.VerifySignatureResponse"),
					},
				},
			},
		},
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
func HandleReflectionOrForward(method string, payload []byte, metadata map[string]string, serviceName string, forward func(string, []byte, map[string]string) ([]byte, error)) ([]byte, error) {
	log.Printf("HandleReflectionOrForward: checking method=%q, isReflection=%v", method, isReflectionMethod(method))

	if isReflectionMethod(method) {
		log.Printf("HandleReflectionOrForward: handling as reflection request for service=%s", serviceName)
		// Create reflection handler for this service
		var serviceNames []string
		switch serviceName {
		case "job_creation":
			serviceNames = []string{"gitlab.job_creation.v1.JobCreation"}
		case "signing":
			serviceNames = []string{"gitlab.signing.v1.Signing"}
		default:
			return nil, fmt.Errorf("unknown service: %s", serviceName)
		}

		handler := NewReflectionStreamHandler(serviceNames)
		return handler.HandleStream(payload)
	}

	// Not a reflection request, forward to actual handler
	log.Printf("HandleReflectionOrForward: forwarding to business handler")
	return forward(method, payload, metadata)
}
