package types

import "time"

type WalletInfo struct {
	ID        string     `json:"id"`
	PublicKey string     `json:"publicKey"`
	CreatedAt time.Time  `json:"createdAt"`
	NParties  int        `json:"nParties"`
	Threshold int        `json:"threshold"`
	Type      WalletType `json:"type"`
}

type WalletData struct {
	Info       WalletInfo `json:"info"`
	PartyNames []string   `json:"partyNames"`
}

type Storage struct {
	DataDir string
}
