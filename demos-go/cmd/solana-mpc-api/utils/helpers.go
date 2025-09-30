package utils

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/mpc"

	"github.com/mr-tron/base58/base58"
)

func WriteJSONResponse(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func WriteErrorResponse(w http.ResponseWriter, status int, message string) {
	WriteJSONResponse(w, status, map[string]string{"error": message})
}

func GetSolanaPublicKeyFromKeyShare(keyShare mpc.EDDSAMPCKey) (string, error) {
	pubKeyPoint, err := keyShare.Q()
	if err != nil {
		return "", fmt.Errorf("failed to get public key point from key share: %v", err)
	}
	pubKeyBytes := pubKeyPoint.Bytes() // Use the Point's Bytes() method

	// Ed25519 public keys from the MPC library include a 2-byte prefix.
	// Strip the prefix to get the raw 32-byte public key for Solana.
	if len(pubKeyBytes) == 34 {
		pubKeyBytes = pubKeyBytes[2:] // Remove the 2-byte prefix
	}

	// Ensure the public key is exactly 32 bytes for Solana.
	if len(pubKeyBytes) != 32 {
		return "", fmt.Errorf("invalid Ed25519 public key length: got %d, want 32", len(pubKeyBytes))
	}

	// Solana uses Base58 encoding for public keys.
	return base58.Encode(pubKeyBytes), nil
}
