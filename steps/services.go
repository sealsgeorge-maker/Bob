package steps

import (
	"fmt"
	"log"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// MockJobCreationHandler is a mock implementation of the job_creation service
type MockJobCreationHandler struct{}

// Handle processes job_creation service requests
func (m *MockJobCreationHandler) Handle(method string, payload []byte, metadata map[string]string) ([]byte, error) {
	log.Printf("MockJobCreationHandler: method=%s, payload_size=%d, metadata=%v", method, len(payload), metadata)

	// Check if this is a reflection request
	return HandleReflectionOrForward(method, payload, metadata, "job_creation", m.handleBusinessMethod)
}

// handleBusinessMethod handles actual business logic methods
func (m *MockJobCreationHandler) handleBusinessMethod(method string, payload []byte, metadata map[string]string) ([]byte, error) {
	// Mock response based on method
	switch method {
	case "/gitlab.job_creation.v1.JobCreation/CreateJobs":
		// Build mock CreateJobsResponse using protobuf
		return buildCreateJobsResponse()

	case "/gitlab.job_creation.v1.JobCreation/GetJob":
		// Build mock GetJobResponse using protobuf
		return buildGetJobResponse()

	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

// buildCreateJobsResponse creates a protobuf-encoded CreateJobsResponse
func buildCreateJobsResponse() ([]byte, error) {
	// Find the file descriptor
	fileDesc, err := protoregistry.GlobalFiles.FindFileByPath("job_creation.proto")
	if err != nil {
		log.Printf("Failed to find job_creation.proto: %v", err)
		return nil, fmt.Errorf("finding file descriptor: %w", err)
	}

	// Find the CreateJobsResponse message descriptor
	msgDesc := fileDesc.Messages().ByName("CreateJobsResponse")
	if msgDesc == nil {
		return nil, fmt.Errorf("CreateJobsResponse message not found in file descriptor")
	}

	// Create dynamic message
	msg := dynamicpb.NewMessage(msgDesc)

	// Find Job message descriptor
	jobDesc := fileDesc.Messages().ByName("Job")
	if jobDesc == nil {
		return nil, fmt.Errorf("Job message not found in file descriptor")
	}

	job := dynamicpb.NewMessage(jobDesc)
	job.Set(jobDesc.Fields().ByName("id"), protoreflect.ValueOfString("mock-job-1"))
	job.Set(jobDesc.Fields().ByName("status"), protoreflect.ValueOfString("created"))
	job.Set(jobDesc.Fields().ByName("name"), protoreflect.ValueOfString("mock job"))

	// Create list of jobs
	jobsList := msg.Mutable(msgDesc.Fields().ByName("jobs")).List()
	jobsList.Append(protoreflect.ValueOfMessage(job))

	// Marshal to bytes
	return proto.Marshal(msg)
}

// buildGetJobResponse creates a protobuf-encoded GetJobResponse
func buildGetJobResponse() ([]byte, error) {
	// Find the file descriptor
	fileDesc, err := protoregistry.GlobalFiles.FindFileByPath("job_creation.proto")
	if err != nil {
		return nil, fmt.Errorf("finding file descriptor: %w", err)
	}

	// Find GetJobResponse message descriptor
	responseDesc := fileDesc.Messages().ByName("GetJobResponse")
	if responseDesc == nil {
		return nil, fmt.Errorf("GetJobResponse message not found in file descriptor")
	}

	// Find Job message descriptor
	jobDesc := fileDesc.Messages().ByName("Job")
	if jobDesc == nil {
		return nil, fmt.Errorf("Job message not found in file descriptor")
	}

	// Create Job message
	job := dynamicpb.NewMessage(jobDesc)
	job.Set(jobDesc.Fields().ByName("id"), protoreflect.ValueOfString("mock-job-1"))
	job.Set(jobDesc.Fields().ByName("status"), protoreflect.ValueOfString("running"))
	job.Set(jobDesc.Fields().ByName("name"), protoreflect.ValueOfString("mock job"))

	// Create GetJobResponse with the job
	response := dynamicpb.NewMessage(responseDesc)
	response.Set(responseDesc.Fields().ByName("job"), protoreflect.ValueOfMessage(job))

	return proto.Marshal(response)
}

// MockSigningHandler is a mock implementation of the signing service
type MockSigningHandler struct{}

// Handle processes signing service requests
func (m *MockSigningHandler) Handle(method string, payload []byte, metadata map[string]string) ([]byte, error) {
	log.Printf("MockSigningHandler: method=%s, payload_size=%d, metadata=%v", method, len(payload), metadata)

	// Check if this is a reflection request
	return HandleReflectionOrForward(method, payload, metadata, "signing", m.handleBusinessMethod)
}

// handleBusinessMethod handles actual business logic methods
func (m *MockSigningHandler) handleBusinessMethod(method string, payload []byte, metadata map[string]string) ([]byte, error) {
	// Mock response based on method
	switch method {
	case "/gitlab.signing.v1.Signing/SignArtifact":
		// Build mock SignArtifactResponse using protobuf
		return buildSignArtifactResponse()

	case "/gitlab.signing.v1.Signing/VerifySignature":
		// Build mock VerifySignatureResponse using protobuf
		return buildVerifySignatureResponse()

	default:
		return nil, fmt.Errorf("unknown method: %s", method)
	}
}

// buildSignArtifactResponse creates a protobuf-encoded SignArtifactResponse
func buildSignArtifactResponse() ([]byte, error) {
	// Find the file descriptor
	fileDesc, err := protoregistry.GlobalFiles.FindFileByPath("signing.proto")
	if err != nil {
		log.Printf("Failed to find signing.proto: %v", err)
		return nil, fmt.Errorf("finding file descriptor: %w", err)
	}

	// Find SignArtifactResponse message descriptor
	msgDesc := fileDesc.Messages().ByName("SignArtifactResponse")
	if msgDesc == nil {
		return nil, fmt.Errorf("SignArtifactResponse message not found in file descriptor")
	}

	// Create dynamic message
	msg := dynamicpb.NewMessage(msgDesc)

	// Set fields
	msg.Set(msgDesc.Fields().ByName("signature"), protoreflect.ValueOfString("mock-signature-base64-encoded"))
	msg.Set(msgDesc.Fields().ByName("algorithm"), protoreflect.ValueOfString("RSA-SHA256"))
	msg.Set(msgDesc.Fields().ByName("success"), protoreflect.ValueOfBool(true))

	// Marshal to bytes
	return proto.Marshal(msg)
}

// buildVerifySignatureResponse creates a protobuf-encoded VerifySignatureResponse
func buildVerifySignatureResponse() ([]byte, error) {
	// Find the file descriptor
	fileDesc, err := protoregistry.GlobalFiles.FindFileByPath("signing.proto")
	if err != nil {
		log.Printf("Failed to find signing.proto: %v", err)
		return nil, fmt.Errorf("finding file descriptor: %w", err)
	}

	// Find VerifySignatureResponse message descriptor
	msgDesc := fileDesc.Messages().ByName("VerifySignatureResponse")
	if msgDesc == nil {
		return nil, fmt.Errorf("VerifySignatureResponse message not found in file descriptor")
	}

	// Create dynamic message
	msg := dynamicpb.NewMessage(msgDesc)

	// Set fields
	msg.Set(msgDesc.Fields().ByName("valid"), protoreflect.ValueOfBool(true))
	msg.Set(msgDesc.Fields().ByName("message"), protoreflect.ValueOfString("Mock signature is valid"))

	// Marshal to bytes
	return proto.Marshal(msg)
}
