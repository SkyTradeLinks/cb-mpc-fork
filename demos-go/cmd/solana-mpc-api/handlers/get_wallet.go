package handlers

import (
	"fmt"
	"net/http"
	"solana-mpc-api/types"
	"solana-mpc-api/utils"
)

func HandleGetWallet(server *types.Server, w http.ResponseWriter, r *http.Request) {

	walletID := r.URL.Query().Get("walletId")
	if walletID == "" {
		utils.WriteErrorResponse(w, http.StatusBadRequest, "wallet ID is required")
		return
	}

	walletData, err := utils.LoadWallet(server.Storage, walletID)
	if err != nil {
		if err.Error() == "wallet not found" {
			utils.WriteErrorResponse(w, http.StatusNotFound, "wallet not found")
		} else {
			utils.WriteErrorResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to load wallet: %v", err))
		}
		return
	}

	utils.WriteJSONResponse(w, http.StatusOK, walletData.Info)
}
