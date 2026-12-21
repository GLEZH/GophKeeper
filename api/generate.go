// Package pb contains the generated KeeperService contract and the Secret payload format
package pb

//go:generate protoc --go_out=. --go_opt=paths=source_relative --go_opt=default_api_level=API_OPAQUE --go-grpc_out=. --go-grpc_opt=paths=source_relative keeper.proto secret.proto
