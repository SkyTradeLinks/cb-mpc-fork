package types

import (
	"github.com/coinbase/cb-mpc/demos-go/cb-mpc-go/api/transport/mtls"
)

type Server struct {
	Config    *Config
	Messenger *mtls.MTLSMessenger
	Storage   *Storage
}

type Config struct {
	Port         string            `yaml:"port"`
	Threshold    int               `yaml:"threshold"`
	PartyNames   []string          `yaml:"partyNames"`
	RoleIndex    int               `yaml:"roleIndex"`
	PartyHttpMap map[string]string `yaml:"partyHttpMap"`
}

// YAMLConfig represents the structure of the YAML configuration file
type YAMLConfig struct {
	CAFile    string `yaml:"caFile"`
	CertFile  string `yaml:"certFile"`
	KeyFile   string `yaml:"keyFile"`
	Port      string `yaml:"port"`
	Threshold int    `yaml:"threshold"`
	NParties  int    `yaml:"nParties"`
	Parties   []struct {
		MtlsAddress string `yaml:"mtlsAddress"`
		HttpAddress string `yaml:"httpAddress"`
		Cert        string `yaml:"cert"`
	} `yaml:"parties"`
}
