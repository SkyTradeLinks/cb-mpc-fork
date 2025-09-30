module solana-mpc-api

go 1.24.5

require (
	github.com/coinbase/cb-mpc/demos-go/cb-mpc-go v0.0.0-20250925142022-cc4265d32ae5
	github.com/google/uuid v1.6.0
	github.com/gorilla/mux v1.8.1
	github.com/mr-tron/base58 v1.2.0
	gopkg.in/yaml.v2 v2.4.0
)

replace github.com/coinbase/cb-mpc/demos-go/cb-mpc-go => ../../cb-mpc-go

require golang.org/x/sync v0.15.0 // indirect
