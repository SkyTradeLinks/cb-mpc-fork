package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"solana-mpc-api/handlers"
	"solana-mpc-api/types"
	"solana-mpc-api/utils"
	"syscall"
	"time"

	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/transport/mtls"
	"gopkg.in/yaml.v2"

	"strconv"

	"github.com/gorilla/mux"
)

func setupRoutes(server *types.Server, router *mux.Router) {
	// Enable CORS for all routes
	router.Use(corsMiddleware)

	// API routes
	api := router.PathPrefix("/api/v1").Subrouter()

	// Health check
	api.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		handlers.HandleHealth(server, w, r)
	}).Methods("GET")

	// Get wallet
	api.HandleFunc("/wallet", func(w http.ResponseWriter, r *http.Request) {
		handlers.HandleGetWallet(server, w, r)
	}).Methods("GET", "OPTIONS")

	// Generate wallet
	api.HandleFunc("/wallet", func(w http.ResponseWriter, r *http.Request) {
		handlers.HandleGenerateWallet(server, w, r)
	}).Methods("POST")

	// Sign transaction
	api.HandleFunc("/wallet/sign", func(w http.ResponseWriter, r *http.Request) {
		handlers.HandleSignTransaction(server, w, r)
	}).Methods("POST")

	// Refresh wallet
	api.HandleFunc("/wallet/refresh", func(w http.ResponseWriter, r *http.Request) {
		handlers.HandleRefreshWallet(server, w, r)
	}).Methods("POST")

	// Dispatcher init endpoint
	api.HandleFunc("/dispatcher/init", func(w http.ResponseWriter, r *http.Request) {
		handlers.HandleDispatcherMessage(server, w, r)
	}).Methods("POST")

}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// LoadYAMLConfig loads and parses the YAML configuration file
func LoadYAMLConfig(configPath string) (*types.YAMLConfig, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %v", err)
	}

	var config types.YAMLConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parsing YAML config: %v", err)
	}

	return &config, nil
}

func configureNode(server *types.Server, configPath string) error {
	yamlConfig, err := LoadYAMLConfig(configPath)

	if err != nil {
		return fmt.Errorf("loading YAML config: %v", err)
	}

	// store port and threshold
	server.Config.Port = yamlConfig.Port
	server.Config.Threshold = yamlConfig.Threshold

	// Load CA certificate
	caCertPEM, err := os.ReadFile(yamlConfig.CAFile)
	if err != nil {
		return fmt.Errorf("reading CA certificate: %v", err)
	}

	caCertPool := x509.NewCertPool()
	if !caCertPool.AppendCertsFromPEM(caCertPEM) {
		return fmt.Errorf("failed to parse CA certificate")
	}

	// Load current party's TLS certificate and key
	tlsCert, err := tls.LoadX509KeyPair(yamlConfig.CertFile, yamlConfig.KeyFile)
	if err != nil {
		return fmt.Errorf("loading TLS certificate and key: %v", err)
	}

	// Determine self index by matching cert file with parties list
	selfIndex := -1
	for i, party := range yamlConfig.Parties {
		if party.Cert == yamlConfig.CertFile {
			selfIndex = i
			break
		}
	}

	// Build parties map and name-to-index mapping
	parties := make(map[int]mtls.PartyConfig)
	nameToIndex := make(map[string]int)

	partyNames := make([]string, 0, yamlConfig.NParties)
	partyHttpMap := make(map[string]string)

	for i, partyConfig := range yamlConfig.Parties {
		// Load party certificate
		certPEM, err := os.ReadFile(partyConfig.Cert)
		if err != nil {
			return fmt.Errorf("reading certificate for party %d: %v", i, err)
		}

		block, _ := pem.Decode(certPEM)
		if block == nil {
			return fmt.Errorf("failed to decode PEM certificate for party %d", i)
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("parsing certificate for party %d: %v", i, err)
		}

		// Generate party name from certificate
		partyName, err := mtls.PartyNameFromCertificate(cert)
		if err != nil {
			return fmt.Errorf("generating party name for party %d: %v", i, err)
		}

		print(partyName)

		parties[i] = mtls.PartyConfig{
			Address: partyConfig.MtlsAddress,
			Cert:    cert,
		}
		nameToIndex[partyName] = i

		log.Printf("Party %d: %s", i, partyName)
		partyNames = append(partyNames, partyName)

		partyHttpMap[partyName] = partyConfig.HttpAddress
	}

	// Create MTLS config
	mtlsConfig := mtls.Config{
		Parties:     parties,
		CertPool:    caCertPool,
		TLSCert:     tlsCert,
		NameToIndex: nameToIndex,
		SelfIndex:   selfIndex,
	}

	// Create and return MTLSMessenger
	messenger, err := mtls.NewMTLSMessenger(mtlsConfig)
	if err != nil {
		return fmt.Errorf("creating MTLS messenger: %v", err)
	}

	server.Messenger = messenger
	server.Config.PartyNames = partyNames
	server.Config.RoleIndex = selfIndex
	server.Config.PartyHttpMap = partyHttpMap

	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: ./program <config.yaml>")
		os.Exit(1)
	}

	configPath := os.Args[1]

	storage, err := utils.NewStorage("./data")
	if err != nil {
		log.Fatalf("Failed to create storage: %v", err)
	}

	server := &types.Server{
		Config:  &types.Config{},
		Storage: storage,
	}

	if err := configureNode(server, configPath); err != nil {
		log.Fatalf("Failed to configure node: %v", err)
	}

	// Set up graceful shutdown
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	router := mux.NewRouter()
	setupRoutes(server, router)

	portInt, err := strconv.Atoi(server.Config.Port)
	if err != nil {
		log.Fatalf("Invalid port number: %s", server.Config.Port)
	}

	port := fmt.Sprintf(":%d", portInt)

	// Start server in a goroutine
	srv := &http.Server{
		Addr:    port,
		Handler: router,
	}

	go func() {
		log.Printf("Starting server on %s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	// Wait for interrupt signal
	<-c
	log.Println("Shutting down gracefully...")

	// Cleanup messenger
	if server.Messenger != nil {
		if err := server.Messenger.Close(); err != nil {
			log.Printf("Error closing messenger: %v", err)
		}
	}

	// Shutdown HTTP server
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Server shutdown error: %v", err)
	}

	log.Println("Server stopped")
}
