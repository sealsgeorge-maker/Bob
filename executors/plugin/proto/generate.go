package pb

//go:generate protoc -I ./ ./executor.proto --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:.
