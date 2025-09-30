package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"solana-mpc-api/types"
)

func NewStorage(dataDir string) (*types.Storage, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %v", err)
	}

	return &types.Storage{
		DataDir: dataDir,
	}, nil
}

func SaveWallet(s *types.Storage, walletData *types.WalletData) error {

	filename := filepath.Join(s.DataDir, fmt.Sprintf("wallet_%s.json", walletData.Info.ID))

	data, err := json.MarshalIndent(walletData, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal wallet data: %v", err)
	}

	if err := os.WriteFile(filename, data, 0600); err != nil {
		return fmt.Errorf("failed to write wallet file: %v", err)
	}

	return nil
}

func LoadWallet(s *types.Storage, walletID string) (*types.WalletData, error) {
	filename := filepath.Join(s.DataDir, fmt.Sprintf("wallet_%s.json", walletID))

	data, err := os.ReadFile(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("wallet not found")
		}
		return nil, fmt.Errorf("failed to read wallet file: %v", err)
	}

	var walletData types.WalletData
	if err := json.Unmarshal(data, &walletData); err != nil {
		return nil, fmt.Errorf("failed to unmarshal wallet data: %v", err)
	}

	return &walletData, nil
}

func WalletExists(s *types.Storage, walletID string) bool {
	filename := filepath.Join(s.DataDir, fmt.Sprintf("wallet_%s.json", walletID))
	_, err := os.Stat(filename)
	return err == nil
}

func SharePath(s *types.Storage, walletID string, index int) string {
	dir := filepath.Join(s.DataDir, "shares")
	_ = os.MkdirAll(dir, 0700)

	return filepath.Join(dir, fmt.Sprintf("wallet_%sshare%d.bin", walletID, index))
}

func LoadShare(s *types.Storage, walletID string, index int) ([]byte, error) {
	filename := SharePath(s, walletID, index)

	data, err := os.ReadFile(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("share not found")
		}
		return nil, fmt.Errorf("failed to read share file: %v", err)
	}

	return data, nil
}

func ShareExists(s *types.Storage, walletID string, index int) bool {
	filename := SharePath(s, walletID, index)
	_, err := os.Stat(filename)
	return err == nil
}

func DeleteShare(s *types.Storage, walletID string, index int) error {
	filename := SharePath(s, walletID, index)

	if err := os.Remove(filename); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("share not found")
		}
		return fmt.Errorf("failed to delete share file: %v", err)
	}

	return nil
}

// SaveShare writes a party's share to disk atomically with 0600 permissions.
func SaveShare(s *types.Storage, walletID string, index int, data []byte) error {
	path := SharePath(s, walletID, index)
	tmp := path + ".tmp"

	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("failed to write share temp file: %v", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		// Attempt to remove temp file on error (best-effort)
		_ = os.Remove(tmp)
		return fmt.Errorf("failed to atomically move share file into place: %v", err)
	}
	return nil
}
