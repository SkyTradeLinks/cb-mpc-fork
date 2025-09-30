package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"solana-mpc-api/types"
	"solana-mpc-api/utils"
	"time"
)

type DispatcherAction string

const (
	GenerateWallet  DispatcherAction = "generate"
	SignTransaction DispatcherAction = "sign"
	RefreshWallet   DispatcherAction = "refresh"
)

type DispatcherMessage struct {
	WalletID           string           `json:"walletId"`
	Type               types.WalletType `json:"type"`
	Threshold          int              `json:"threshold"`
	SessionID          string           `json:"sessionId"`
	Action             DispatcherAction `json:"action"`
	EncodedTransaction string           `json:"encodedTransaction"`
	CoordinatorIndex   int              `json:"coordinatorIndex"`
	SelectedParties    []int            `json:"selectedParties"`
}

type DispatcherResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// sendDispatcherMessage sends a Dispatcher message to a specific party
func sendDispatcherMessage(partyAddress string, message DispatcherMessage) error {
	jsonData, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshaling Dispatcher message: %v", err)
	}

	// Construct the full URL - assuming HTTP for simplicity, use HTTPS in production
	url := fmt.Sprintf("http://%s/api/v1/dispatcher/init", partyAddress)

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	resp, err := client.Post(url, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("sending Dispatcher message to %s: %v", partyAddress, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Dispatcher message request failed with status %d", resp.StatusCode)
	}

	return nil
}

// sendDispatcherMessageToAllParties sends Dispatcher messages to all other parties
func sendDispatcherMessageToAllParties(server *types.Server, message DispatcherMessage) error {

	for i := 0; i < len(server.Config.PartyNames); i++ {
		if i != server.Config.RoleIndex {
			// Get party address - you'll need to add this to your config

			partyName := server.Config.PartyNames[i]
			partyAddress := server.Config.PartyHttpMap[partyName]

			go func(addr string, msg DispatcherMessage) {
				if err := sendDispatcherMessage(addr, msg); err != nil {
					log.Printf("Failed to send Dispatcher message to %s: %v", addr, err)
				}
			}(partyAddress, message)
		}
	}

	return nil
}

func generateOtherParties(server *types.Server, threshold int) ([]int, error) {

	// Get all party indices except current server
	var otherParties []int
	for i := 0; i < len(server.Config.PartyNames); i++ {
		if i != server.Config.RoleIndex {
			otherParties = append(otherParties, i)
		}
	}

	// Check if we have at least 2 other parties
	if len(otherParties) < threshold {
		return nil, fmt.Errorf("not enough parties to select %d random ones (have %d)", threshold, len(otherParties))
	}

	// Shuffle and take first 2
	rand.Shuffle(len(otherParties), func(i, j int) {
		otherParties[i], otherParties[j] = otherParties[j], otherParties[i]
	})

	selectedParties := otherParties[:threshold]

	return selectedParties, nil
}

func sendDispatcherMessageToSelectedParties(server *types.Server, message DispatcherMessage, selectedParties []int) error {

	// Send messages to selected parties
	for _, i := range selectedParties {
		if i == server.Config.RoleIndex {
			continue
		}
		partyName := server.Config.PartyNames[i]
		partyAddress := server.Config.PartyHttpMap[partyName]

		go func(addr string, msg DispatcherMessage) {
			if err := sendDispatcherMessage(addr, msg); err != nil {
				log.Printf("Failed to send Dispatcher message to %s: %v", addr, err)
			}
		}(partyAddress, message)
	}

	return nil
}

func HandleDispatcherMessage(s *types.Server, w http.ResponseWriter, r *http.Request) {
	var msg DispatcherMessage
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "invalid request body")
		return
	}

	log.Printf("Party %d received Dispatcher message for wallet %s (session %s)",
		s.Config.RoleIndex, msg.WalletID, msg.SessionID)

	// Validate the message
	if msg.Threshold <= 0 || msg.Threshold > len(s.Config.PartyNames) {
		utils.WriteErrorResponse(w, http.StatusBadRequest,
			fmt.Sprintf("invalid threshold %d for party count %d", msg.Threshold, len(s.Config.PartyNames)))
		return
	}

	// Start Dispatcher process in a goroutine (non-coordinator)
	go func() {
		log.Printf("Party %d starting Dispatcher process as participant...", s.Config.RoleIndex)
		_, err := runDispatcherProcess(s, msg, false)
		if err != nil {
			log.Printf("Party %d Dispatcher process failed: %v", s.Config.RoleIndex, err)
		} else {
			log.Printf("Party %d Dispatcher process completed successfully", s.Config.RoleIndex)
		}
	}()

	// Return success immediately
	utils.WriteJSONResponse(w, http.StatusOK, DispatcherResponse{
		Status:  "success",
		Message: "Dispatcher process started",
	})
}

// runDispatcherProcess executes the Dispatcher process for both coordinator and participants
func runDispatcherProcess(s *types.Server, msg DispatcherMessage, isCoordinator bool) (string, error) {

	if msg.Action == GenerateWallet {
		pubKey, err := InternalGenerateWallet(s, msg, isCoordinator)
		if err != nil {
			return "", err
		}
		return pubKey, nil
	} else if msg.Action == RefreshWallet {
		pubKey, err := InternalRefreshWallet(s, msg, isCoordinator)
		if err != nil {
			return "", err
		}
		return pubKey, nil
	} else if msg.Action == SignTransaction {
		encodedSignedTransaction, err := InternalSignTransaction(s, msg, isCoordinator)
		if err != nil {
			return "", err
		}
		return encodedSignedTransaction, nil
	}

	return "", fmt.Errorf("invalid action %s", msg.Action)

}
