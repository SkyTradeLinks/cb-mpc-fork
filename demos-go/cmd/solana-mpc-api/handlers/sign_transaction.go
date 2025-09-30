package handlers

import (
	"bytes"
	"encoding/base64"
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

type SignTransactionRequest struct {
	WalletID           string `json:"walletId"`
	EncodedTransaction string `json:"encodedTransaction"`
}

type SignTransactionResponse struct {
	EncodedSignedTransaction string `json:"encodedSignedTransaction"`
}

func HandleSignTransaction(s *types.Server, w http.ResponseWriter, r *http.Request) {
	var req SignTransactionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.WalletID == "" {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "walletId is required for sign transaction")
		return
	}

	// Check if wallet exists by trying to load the wallet
	walletData, err := utils.LoadWallet(s.Storage, req.WalletID)
	if err != nil {
		utils.WriteErrorResponse(w, http.StatusNotFound,
			fmt.Sprintf("wallet %s not found or key share not accessible", req.WalletID))
		return
	}

	// Generate a unique session ID for this sign transaction job
	sessionID := uuid.NewString()

	threshold := walletData.Info.Threshold

	startMessage := DispatcherMessage{
		WalletID:           req.WalletID,
		Type:               walletData.Info.Type,
		Threshold:          threshold,
		SessionID:          sessionID,
		Action:             SignTransaction,
		EncodedTransaction: req.EncodedTransaction,
		CoordinatorIndex:   s.Config.RoleIndex,
	}

	if walletData.Info.Type == types.WalletTypeThreshold {
		selectedParties, err := generateOtherParties(s, threshold-1)
		if err != nil {
			utils.WriteErrorResponse(w, http.StatusInternalServerError,
				fmt.Sprintf("failed to select parties: %v", err))
			return
		}

		selectedParties = append([]int{s.Config.RoleIndex}, selectedParties...)

		startMessage.SelectedParties = selectedParties

		log.Printf("Sending sign transaction start messages to other parties...")

		if err := sendDispatcherMessageToSelectedParties(s, startMessage, selectedParties); err != nil {
			utils.WriteErrorResponse(w, http.StatusInternalServerError,
				fmt.Sprintf("failed to coordinate sign start: %v", err))
			return
		}
	} else {
		if err := sendDispatcherMessageToAllParties(s, startMessage); err != nil {
			utils.WriteErrorResponse(w, http.StatusInternalServerError,
				fmt.Sprintf("failed to coordinate sign start: %v", err))
			return
		}
	}

	encodedSignedTransaction, err := runDispatcherProcess(s, startMessage, true)

	if err != nil {
		utils.WriteErrorResponse(w, http.StatusInternalServerError,
			fmt.Sprintf("sign process failed: %v", err))
		return
	}

	utils.WriteJSONResponse(w, http.StatusOK, SignTransactionResponse{
		EncodedSignedTransaction: encodedSignedTransaction,
	})
}

func InternalSignTransaction(s *types.Server, msg DispatcherMessage, isCoordinator bool) (string, error) {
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

	// Deserialize the existing key share
	var keyShare mpc.EDDSAMPCKey
	if err := keyShare.UnmarshalBinary(shareBytes); err != nil {
		return "", fmt.Errorf("failed to deserialize existing key share: %v", err)
	}
	defer keyShare.Free()

	var encodedSignedTransaction string

	txBytes, err := base64.StdEncoding.DecodeString(msg.EncodedTransaction)
	if err != nil {
		return "", fmt.Errorf("failed to decode transaction: %v", err)
	}

	if msg.Type == types.WalletTypeThreshold {
		log.Printf("Party %d executing threshold sign...", roleIndex)

		var partyNames []string
		for _, idx := range msg.SelectedParties {
			partyNames = append(partyNames, walletData.PartyNames[idx])
		}

		var partyCount = len(partyNames)

		log.Printf("Party %d running sign tx: walletID=%s, coordinator=%v",
			roleIndex, msg.WalletID, isCoordinator)

		subsetMessenger, oldToNewMap, err := s.Messenger.CreateSubsetMessenger(msg.SelectedParties)
		if err != nil {
			return "", fmt.Errorf("failed to create subset messenger: %v", err)
		}

		// Get the NEW (remapped) index for the current party
		messengerIdx, ok := oldToNewMap[roleIndex]
		if !ok {
			return "", fmt.Errorf("current party %d not found in selected parties %v", roleIndex, msg.SelectedParties)
		}

		job, err := mpc.NewJobMP(subsetMessenger, partyCount, messengerIdx, partyNames)
		if err != nil {
			return "", fmt.Errorf("failed to create JobMP: %v", err)
		}
		defer job.Free()

		cv, e := curve.NewEd25519()
		if e != nil {
			return "", fmt.Errorf("failed to create curve for additive conversion: %v", e)
		}

		threshold := walletData.Info.Threshold

		// Ensure we release curve native resources when done.
		defer cv.Free()

		kids := make([]*mpc.AccessNode, partyCount)
		for i, pname := range partyNames {
			kids[i] = mpc.Leaf(pname)
		}
		root := mpc.Threshold("", threshold, kids...)
		ac := &mpc.AccessStructure{Root: root, Curve: cv}

		additiveShare, err := keyShare.ToAdditiveShare(ac, partyNames)
		if err != nil {
			log.Printf("[local sign] failed to convert to additive share for party %d: %v", roleIndex, err)
			return "", fmt.Errorf("failed to convert key share to additive share: %v", err)
		}

		// Ensure native resource freed
		defer additiveShare.Free()

		signResp, err := mpc.EDDSAMPCSign(job, &mpc.EDDSAMPCSignRequest{
			KeyShare:          additiveShare,
			Message:           txBytes,
			SignatureReceiver: msg.CoordinatorIndex,
		})

		if err != nil {
			return "", fmt.Errorf("failed to sign transaction: %v", err)
		}

		if isCoordinator {
			encodedSignedTransaction = convertSignatureToSolanaTx(signResp.Signature, txBytes)
		}

	} else {
		log.Printf("Party %d executing n-of-n sign...", roleIndex)

		partyNames := walletData.PartyNames
		var partyCount = len(partyNames)

		log.Printf("Party %d running sign tx: walletID=%s, coordinator=%v",
			roleIndex, msg.WalletID, isCoordinator)

		job, err := mpc.NewJobMP(s.Messenger, partyCount, roleIndex, partyNames)
		if err != nil {
			return "", fmt.Errorf("failed to create JobMP: %v", err)
		}
		defer job.Free()

		signResp, err := mpc.EDDSAMPCSign(job, &mpc.EDDSAMPCSignRequest{
			KeyShare:          keyShare,
			Message:           txBytes,
			SignatureReceiver: msg.CoordinatorIndex,
		})

		if err != nil {
			return "", fmt.Errorf("failed to sign transaction: %v", err)
		}

		if isCoordinator {
			encodedSignedTransaction = convertSignatureToSolanaTx(signResp.Signature, txBytes)
		}

	}

	return encodedSignedTransaction, nil

}

func convertSignatureToSolanaTx(signature []byte, txBytes []byte) string {
	var signedTxBuffer bytes.Buffer

	// Compact-u8 for 1 signature
	signedTxBuffer.WriteByte(0x01)
	// Write the 64-byte signature
	signedTxBuffer.Write(signature)
	// Write the original message bytes (which were signed)
	signedTxBuffer.Write(txBytes)

	return base64.StdEncoding.EncodeToString(signedTxBuffer.Bytes())
}
