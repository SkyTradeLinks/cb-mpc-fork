package handlers

import (
	"net/http"
	"solana-mpc-api/types"
	"solana-mpc-api/utils"
	"time"
)

type HealthResponse struct {
	Status    string `json:"status"`
	Timestamp string `json:"timestamp"`
}

// handleHealth returns server health status and includes messenger status in logs.
func HandleHealth(s *types.Server, w http.ResponseWriter, r *http.Request) {
	status := "healthy"
	ts := time.Now().UTC().Format(time.RFC3339)
	// if s.Messenger() != nil {
	// 	if mm, ok := s.Messenger().(*mtls.MTLSMessenger); ok {
	// 		log.Printf("Messenger status: %s", mm.Status())
	// 	}
	// }
	utils.WriteJSONResponse(w, http.StatusOK, HealthResponse{
		Status:    status,
		Timestamp: ts,
	})
}
