#!/usr/bin/env bash
set -euo pipefail

# Defaults
NODES=5
START_PORT=8080
CERT_DIR=""
BINARY="./solana-mpc-api"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOG_DIR="${SCRIPT_DIR}/logs"

print_usage() {
	cat <<EOF
Usage: $0 [-n NODES] [-p START_PORT] [-o CERT_DIR] [-b BINARY]

  -n NODES       Number of node instances to start (default: ${NODES})
  -p START_PORT  First port to use; subsequent nodes use START_PORT + i (default: ${START_PORT})
  -o CERT_DIR    Directory for certificates. If not provided, defaults to ${SCRIPT_DIR}/certs
  -b BINARY      Path to the server binary to run (default: ./solana-mpc-api in script dir)
  -h             Show this help
EOF
}

# Parse args
while getopts "n:p:o:b:h" opt; do
	case "${opt}" in
	n) NODES="${OPTARG}" ;;
	p) START_PORT="${OPTARG}" ;;
	o) CERT_DIR="${OPTARG}" ;;
	b) BINARY="${OPTARG}" ;;
	h)
		print_usage
		exit 0
		;;
	*)
		print_usage
		exit 1
		;;
	esac
done

# Set default cert directory if not provided
if [[ -z "${CERT_DIR}" ]]; then
	CERT_DIR="${SCRIPT_DIR}/certs"
fi

mkdir -p "${LOG_DIR}"
mkdir -p "${CERT_DIR}"

generate_ca_cert() {
	local ca_key="${CERT_DIR}/ca-key.pem"
	local ca_cert="${CERT_DIR}/ca.pem"

	if [[ -f "${ca_cert}" ]]; then
		echo "CA certificate already exists at ${ca_cert}"
		return 0
	fi

	echo "Generating CA certificate..."

	# Generate CA private key
	openssl genrsa -out "${ca_key}" 4096

	# Generate CA certificate
	openssl req -new -x509 -days 365 -key "${ca_key}" -out "${ca_cert}" \
		-subj "/C=US/ST=California/L=San Francisco/O=My Company/CN=MPC-CA"

	echo "CA certificate generated at ${ca_cert}"
}

substitute_with_defaults() {
	local template_file="$1"
	local output_file="$2"

	# Set defaults
	export KEY_SIZE="2048"
	export COUNTRY="US"
	export STATE="California"
	export CITY="San Francisco"
	export ORGANIZATION="My Company"
	export IP_1="127.0.0.1"

	envsubst <"$template_file" >"$output_file"
}

generate_node_cert() {
	local node_id=$1
	local common_name="party-${node_id}"
	local dns_name="party-${node_id}.local"

	local node_key="${CERT_DIR}/party-${node_id}-key.pem"
	local node_cert="${CERT_DIR}/party-${node_id}.pem"
	local node_csr="${CERT_DIR}/party-${node_id}.csr"
	local openssl_conf="${CERT_DIR}/party-${node_id}.cnf"

	if [[ -f "${node_cert}" ]]; then
		echo "Certificate for party-${node_id} already exists"
		return 0
	fi

	echo "Generating certificate for party-${node_id}..."

	# Create OpenSSL config from template
	COMMON_NAME="${common_name}" \
		DNS_1="${dns_name}" \
		substitute_with_defaults "${SCRIPT_DIR}/templates/openssl.cnf" "${openssl_conf}"

	# Generate private key
	openssl genrsa -out "${node_key}" 2048

	# Generate certificate signing request
	openssl req -new -key "${node_key}" -out "${node_csr}" -config "${openssl_conf}"

	# Sign certificate with CA
	openssl x509 -req -in "${node_csr}" -CA "${CERT_DIR}/ca.pem" -CAkey "${CERT_DIR}/ca-key.pem" \
		-CAcreateserial -out "${node_cert}" -days 365 -extensions v3_req -extfile "${openssl_conf}"

	# Clean up CSR and config files
	rm "${node_csr}" "${openssl_conf}"

	echo "Certificate generated for party-${node_id}: ${node_cert}"
}

generate_node_config() {
	local node_id=$1
	local port=$((START_PORT + node_id))
	local config_file="${CERT_DIR}/party-${node_id}-config.yaml"

	echo "Generating config for party-${node_id}..."

	# Start with the template
	cp "${SCRIPT_DIR}/templates/config.yaml" "${config_file}"

	# Update the config with node-specific values
	sed -i "s|caFile: \"\"|caFile: \"${CERT_DIR}/ca.pem\"|" "${config_file}"
	sed -i "s|certFile: \"\"|certFile: \"${CERT_DIR}/party-${node_id}.pem\"|" "${config_file}"
	sed -i "s|keyFile: \"\"|keyFile: \"${CERT_DIR}/party-${node_id}-key.pem\"|" "${config_file}"
	sed -i "s|port: \"\"|port: \"${port}\"|" "${config_file}"
	sed -i "s|nParties: 5|nParties: ${NODES}|" "${config_file}"

	# Build the parties list
	local parties_section=""
	for ((j = 0; j < NODES; j++)); do
	    local http_port=$((START_PORT + j))
		local party_port=$((START_PORT + 1000 + j))
		parties_section+="\n    - httpAddress: \"127.0.0.1:${http_port}\""
		parties_section+="\n      mtlsAddress: \"127.0.0.1:${party_port}\""
		parties_section+="\n      cert: \"${CERT_DIR}/party-${j}.pem\""
	done

	# Remove the entire parties section (including the parties: key)
	sed -i "/^parties:/,/^cert: \"\"/d" "${config_file}"
	# Then append the new section
	echo -e "parties:${parties_section}" >>"${config_file}"

	echo "Node Configurations Generated"
}

# Array to store process IDs
PIDS=()

# Cleanup function
cleanup() {
	echo "Cleaning up processes..."
	for pid in "${PIDS[@]}"; do
		if kill -0 "$pid" 2>/dev/null; then
			echo "Stopping process $pid"
			kill "$pid"
		fi
	done

	# Wait a bit for graceful shutdown
	sleep 2

	# Force kill if still running
	for pid in "${PIDS[@]}"; do
		if kill -0 "$pid" 2>/dev/null; then
			echo "Force killing process $pid"
			kill -9 "$pid"
		fi
	done

	echo "Cleanup complete"
	exit 0
}

main() {
	echo "Starting certificate and config generation for ${NODES} nodes..."

	# Generate CA certificate first
	generate_ca_cert

	# Generate certificates and configs for each node
	for ((i = 0; i < NODES; i++)); do
		generate_node_cert "${i}"
		generate_node_config "${i}"
	done

	echo "Certificate and config generation complete!"
	echo "CA certificate: ${CERT_DIR}/ca.pem"
	echo "Node certificates: ${CERT_DIR}/party-*.pem"
	echo "Node configs: ${CERT_DIR}/party-*-config.yaml"

	# TODO: Add node startup logic here
	echo "Ready to start ${NODES} nodes on ports ${START_PORT}-$((START_PORT + NODES - 1))"

	go build -o solana-mpc-api

	for ((k = 0; k < NODES; k++)); do
        log_file="${LOG_DIR}/node-${k}.log"
		echo "Starting node $k..."
		nohup ./solana-mpc-api "${CERT_DIR}/party-${k}-config.yaml" >> "${log_file}" 2>&1 &
		PIDS+=($!) # Store the process ID
	done

}

trap cleanup SIGINT SIGTERM EXIT

main "$@"

wait
