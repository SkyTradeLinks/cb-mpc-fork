package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"solana-mpc-api/types"
	"solana-mpc-api/utils"
	"time"

	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/curve"
	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/mpc"
	"github.com/google/uuid"
)

type GenerateWalletRequest struct {
	WalletID string           `json:"walletId"`
	Type     types.WalletType `json:"type"`
}

type GenerateWalletResponse struct {
	WalletID  string `json:"walletId"`
	PublicKey string `json:"publicKey"`
	Message   string `json:"message"`
}

func HandleGenerateWallet(s *types.Server, w http.ResponseWriter, r *http.Request) {
	var req GenerateWalletRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "invalid request body")
		return
	}

	walletID := req.WalletID
	if walletID == "" {
		walletID = uuid.NewString()
	}

	// Generate a unique session ID for this DKG round
	sessionID := uuid.NewString()

	log.Printf("Coordinator (Party %d) starting DKG for wallet %s with session %s",
		s.Config.RoleIndex, walletID, sessionID)

	// Create DKG start message
	startMessage := DispatcherMessage{
		WalletID:  walletID,
		Type:      req.Type,
		Threshold: s.Config.Threshold,
		SessionID: sessionID,
		Action:    GenerateWallet,
	}

	// Send DKG start message to all other parties
	log.Printf("Sending DKG start messages to other parties...")
	if err := sendDispatcherMessageToAllParties(s, startMessage); err != nil {
		utils.WriteErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("failed to coordinate DKG start: %v", err))
		return
	}

	// Wait a moment for other parties to receive the message and prepare

	log.Printf("Starting DKG process as coordinator...")
	pubkey, err := runDispatcherProcess(s, startMessage, true)
	if err != nil {
		utils.WriteErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("DKG process failed: %v", err))
		return
	}

	walletData := &types.WalletData{
		Info: types.WalletInfo{
			ID:        walletID,
			PublicKey: pubkey,
			CreatedAt: time.Now().UTC(),
			NParties:  len(s.Config.PartyNames),
			Threshold: s.Config.Threshold,
			Type:      req.Type,
		},
		PartyNames: s.Config.PartyNames,
	}

	utils.SaveWallet(s.Storage, walletData)

	utils.WriteJSONResponse(w, http.StatusCreated, GenerateWalletResponse{
		WalletID:  walletID,
		PublicKey: pubkey,
		Message:   "Wallet created (distributed)",
	})
}

func InternalGenerateWallet(s *types.Server, msg DispatcherMessage, isCoordinator bool) (string, error) {
	var partyCount = len(s.Config.PartyNames)
	var partyNames = s.Config.PartyNames
	var threshold = msg.Threshold

	log.Printf("Party %d running DKG: walletID=%s, threshold=%d/%d, coordinator=%v",
		s.Config.RoleIndex, msg.WalletID, threshold, partyCount, isCoordinator)

	job, err := mpc.NewJobMP(s.Messenger, partyCount, s.Config.RoleIndex, partyNames)
	if err != nil {
		return "", fmt.Errorf("failed to create JobMP: %v", err)
	}
	defer job.Free()

	cv, err := curve.NewEd25519()
	if err != nil {
		return "", fmt.Errorf("failed to create curve: %v", err)
	}

	var pubkey string

	if msg.Type == types.WalletTypeThreshold {
		kids := make([]*mpc.AccessNode, partyCount)
		for i, pname := range partyNames {
			kids[i] = mpc.Leaf(pname)
		}
		root := mpc.Threshold("", threshold, kids...)
		ac := &mpc.AccessStructure{Root: root, Curve: cv}

		log.Printf("Party %d executing threshold DKG...", s.Config.RoleIndex)

		// Convert session ID to bytes for the MPC library
		sessionIDBytes := []byte(msg.SessionID)

		resp, err := mpc.EDDSAMPCThresholdDKG(job, &mpc.EDDSAMPCThresholdDKGRequest{
			Curve:           cv,
			SessionID:       sessionIDBytes, // Use the coordinated session ID
			AccessStructure: ac,
		})
		if err != nil {
			return "", fmt.Errorf("EDDSAMPCThresholdDKG failed: %v", err)
		}

		// Ensure native resource freed
		defer resp.KeyShare.Free()

		// Serialize and persist only our local share
		shareBytes, err := resp.KeyShare.MarshalBinary()
		if err != nil {
			return "", fmt.Errorf("failed to serialize local share: %v", err)
		}

		if err := utils.SaveShare(s.Storage, msg.WalletID, s.Config.RoleIndex, shareBytes); err != nil {
			return "", fmt.Errorf("failed to persist local share: %v", err)
		}

		// Only coordinator needs to return the public key
		if isCoordinator {
			pub, err := utils.GetSolanaPublicKeyFromKeyShare(resp.KeyShare)
			if err != nil {
				return "", fmt.Errorf("failed to derive pubkey: %v", err)
			}
			pubkey = pub
		}

		log.Printf("Party %d completed threshold DKG successfully", s.Config.RoleIndex)
	} else {
		// n-of-n implementation would go here

		resp, err := mpc.EDDSAMPCKeyGen(job, &mpc.EDDSAMPCKeyGenRequest{
			Curve: cv,
		})

		if err != nil {
			return "", fmt.Errorf("EDDSAMPCKeyGen failed: %v", err)
		}

		// Ensure native resource freed
		defer resp.KeyShare.Free()

		// Serialize and persist only our local share
		shareBytes, err := resp.KeyShare.MarshalBinary()
		if err != nil {
			return "", fmt.Errorf("failed to serialize local share: %v", err)
		}

		if err := utils.SaveShare(s.Storage, msg.WalletID, s.Config.RoleIndex, shareBytes); err != nil {
			return "", fmt.Errorf("failed to persist local share: %v", err)
		}

		// Only coordinator needs to return the public key
		if isCoordinator {
			pub, err := utils.GetSolanaPublicKeyFromKeyShare(resp.KeyShare)
			if err != nil {
				return "", fmt.Errorf("failed to derive pubkey: %v", err)
			}
			pubkey = pub
		}

		log.Printf("Party %d completed n-of-n DKG successfully", s.Config.RoleIndex)
	}

	return pubkey, nil
}
