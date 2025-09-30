package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"solana-mpc-api/types"
	"solana-mpc-api/utils"

	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/curve"
	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/mpc"
	"github.com/google/uuid"
)

type RefreshWalletRequest struct {
	WalletID string `json:"walletId"`
}

type RefreshWalletResponse struct {
	WalletID  string `json:"walletId"`
	PublicKey string `json:"publicKey"`
	Message   string `json:"message"`
}

func HandleRefreshWallet(s *types.Server, w http.ResponseWriter, r *http.Request) {
	var req RefreshWalletRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.WalletID == "" {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "walletId is required for refresh")
		return
	}

	// Check if wallet exists by trying to load the wallet
	walletData, err := utils.LoadWallet(s.Storage, req.WalletID)
	if err != nil {
		utils.WriteErrorResponse(w, http.StatusNotFound,
			fmt.Sprintf("wallet %s not found or key share not accessible", req.WalletID))
		return
	}

	// Generate a unique session ID for this refresh round
	sessionID := uuid.NewString()

	log.Printf("Coordinator (Party %d) starting refresh for wallet %s with session %s",
		s.Config.RoleIndex, req.WalletID, sessionID)

	startMessage := DispatcherMessage{
		WalletID:  req.WalletID,
		Type:      walletData.Info.Type,
		Threshold: walletData.Info.Threshold,
		SessionID: sessionID,
		Action:    RefreshWallet,
	}

	log.Printf("Sending refresh start messages to other parties...")
	if err := sendDispatcherMessageToAllParties(s, startMessage); err != nil {
		utils.WriteErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("failed to coordinate refresh start: %v", err))
		return
	}

	// Wait a moment for other parties to receive the message and prepare
	log.Printf("Waiting for other parties to prepare...")
	// time.Sleep(3 * time.Second)

	// Now start the refresh process as coordinator
	log.Printf("Starting refresh process as coordinator...")
	pubkey, err := runDispatcherProcess(s, startMessage, true)
	if err != nil {
		utils.WriteErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("refresh process failed: %v", err))
		return
	}

	utils.WriteJSONResponse(w, http.StatusOK, RefreshWalletResponse{
		WalletID:  req.WalletID,
		PublicKey: pubkey,
		Message:   "Wallet keyshares refreshed successfully",
	})
}

func InternalRefreshWallet(s *types.Server, msg DispatcherMessage, isCoordinator bool) (string, error) {

	walletData, err := utils.LoadWallet(s.Storage, msg.WalletID)
	if err != nil {
		return "", fmt.Errorf("failed to load wallet data: %v", err)
	}

	roleIndex := s.Config.RoleIndex

	// Load existing key share
	shareBytes, err := utils.LoadShare(s.Storage, msg.WalletID, roleIndex)
	if err != nil {
		return "", fmt.Errorf("failed to load existing key share: %v", err)
	}

	var partyNames = walletData.PartyNames
	var partyCount = len(partyNames)

	log.Printf("Party %d running refresh: walletID=%s, coordinator=%v",
		roleIndex, msg.WalletID, isCoordinator)

	job, err := mpc.NewJobMP(s.Messenger, partyCount, roleIndex, partyNames)
	if err != nil {
		return "", fmt.Errorf("failed to create JobMP: %v", err)
	}
	defer job.Free()

	// Deserialize the existing key share
	var keyShare mpc.EDDSAMPCKey
	if err := keyShare.UnmarshalBinary(shareBytes); err != nil {
		return "", fmt.Errorf("failed to deserialize existing key share: %v", err)
	}
	defer keyShare.Free()

	var pubkey string

	// Convert session ID to bytes for the MPC library
	sessionIDBytes := []byte(msg.SessionID)

	if msg.Type == types.WalletTypeThreshold {
		log.Printf("Party %d executing threshold refresh...", roleIndex)

		cv, err := curve.NewEd25519()
		if err != nil {
			return "", fmt.Errorf("failed to create curve: %v", err)
		}

		kids := make([]*mpc.AccessNode, partyCount)
		for i, pname := range partyNames {
			kids[i] = mpc.Leaf(pname)
		}
		root := mpc.Threshold("", walletData.Info.Threshold, kids...)
		ac := &mpc.AccessStructure{Root: root, Curve: cv}

		// Convert session ID to bytes for the MPC library
		sessionIDBytes := []byte(msg.SessionID)

		resp, err := mpc.EDDSAMPCThresholdDKGRefresh(job, &mpc.EDDSAMPCThresholdDKGRefreshRequest{
			Curve:           cv,
			SessionID:       sessionIDBytes, // Use the coordinated session ID
			AccessStructure: ac,
			KeyShare:        keyShare,
		})

		if err != nil {
			return "", fmt.Errorf("EDDSAMPCThresholdDKGRefresh failed: %v", err)
		}

		// Ensure native resource freed
		defer resp.NewKeyShare.Free()

		// Serialize and persist the new key share
		newShareBytes, err := resp.NewKeyShare.MarshalBinary()
		if err != nil {
			return "", fmt.Errorf("failed to serialize new key share: %v", err)
		}

		if err := utils.SaveShare(s.Storage, msg.WalletID, roleIndex, newShareBytes); err != nil {
			return "", fmt.Errorf("failed to persist new key share: %v", err)
		}

		// Only coordinator needs to return the public key
		if isCoordinator {
			pub, err := utils.GetSolanaPublicKeyFromKeyShare(resp.NewKeyShare)
			if err != nil {
				return "", fmt.Errorf("failed to derive pubkey from refreshed share: %v", err)
			}
			pubkey = pub
		}

		log.Printf("Party %d completed threshold refresh successfully", s.Config.RoleIndex)

	} else {
		log.Printf("Party %d executing n-of-n refresh...", roleIndex)

		// Perform refresh on the key share
		resp, err := mpc.EDDSAMPCRefresh(job, &mpc.EDDSAMPCRefreshRequest{
			KeyShare:  keyShare,
			SessionID: sessionIDBytes,
		})
		if err != nil {
			return "", fmt.Errorf("EDDSAMPCRefresh failed: %v", err)
		}

		// Ensure native resource freed
		defer resp.NewKeyShare.Free()

		// Serialize and persist the new key share
		newShareBytes, err := resp.NewKeyShare.MarshalBinary()
		if err != nil {
			return "", fmt.Errorf("failed to serialize new key share: %v", err)
		}

		if err := utils.SaveShare(s.Storage, msg.WalletID, roleIndex, newShareBytes); err != nil {
			return "", fmt.Errorf("failed to persist new key share: %v", err)
		}

		// Only coordinator needs to return the public key
		if isCoordinator {
			pub, err := utils.GetSolanaPublicKeyFromKeyShare(resp.NewKeyShare)
			if err != nil {
				return "", fmt.Errorf("failed to derive pubkey from refreshed share: %v", err)
			}
			pubkey = pub
		}

		log.Printf("Party %d completed n-of-n refresh successfully", s.Config.RoleIndex)
	}

	return pubkey, nil

}
