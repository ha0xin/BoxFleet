package model

import "encoding/json"

const CanonicalNodeNameHeader = "X-BoxFleet-Node-Name"

const (
	CapabilityOperationsV1         = "operations.v1"
	CapabilityAgentUpdateV1        = "update.agent.v1"
	CapabilitySingBoxUpdateV1      = "update.sing_box.v1"
	CapabilityStreamingDownloadV1  = "download.streaming.v1"
	CapabilityVersionedInstallV1   = "install.versioned.v1"
	CapabilityAgentRestartResumeV1 = "restart_resume.agent.v1"
	CapabilitySingBoxRollbackV1    = "rollback.sing_box.v1"
)

type ApplyResult struct {
	NodeName        string `json:"node_name"`
	ConfigVersionID string `json:"config_version_id"`
	ConfigHash      string `json:"config_hash"`
	Status          string `json:"status"`
	Error           string `json:"error"`
	ReportedAt      string `json:"reported_at"`
}

type Heartbeat struct {
	NodeName             string     `json:"node_name"`
	AgentVersion         string     `json:"agent_version"`
	AgentGOOS            string     `json:"agent_goos,omitempty"`
	AgentGOARCH          string     `json:"agent_goarch,omitempty"`
	Capabilities         []string   `json:"capabilities,omitempty"`
	SingBoxVersion       string     `json:"sing_box_version"`
	Status               string     `json:"status"`
	MemoryBytes          int64      `json:"memory_bytes"`
	RxBytes              int64      `json:"rx_bytes"`
	TxBytes              int64      `json:"tx_bytes"`
	CurrentConfigVersion string          `json:"current_config_version"`
	CurrentConfigHash    string          `json:"current_config_hash"`
	ReportedAt           string          `json:"reported_at"`
	HostSpecs            *HostSpecs      `json:"host_specs,omitempty"`
	NATProfile           *NodeNATProfile `json:"nat_profile,omitempty"`
}

// NATFamilyProbe captures RFC 5780 STUN NAT behavior and interface topology
// for one IP family (IPv4 or IPv6).
type NATFamilyProbe struct {
	Available   bool   `json:"available"`
	Direct      bool   `json:"direct"`
	NATType     string `json:"nat_type"`             // open_internet, symmetric_firewall, full_cone, restricted_cone, port_restricted_cone, cone_nat, symmetric, nat, udp_blocked, unavailable
	Mapping     string `json:"mapping,omitempty"`    // endpoint_independent, address_dependent, address_port_dependent
	Filtering   string `json:"filtering,omitempty"`  // endpoint_independent, address_dependent, address_port_dependent
	PublicIP    string `json:"public_ip,omitempty"`
	PublicPort  int    `json:"public_port,omitempty"`
	STUNServer  string `json:"stun_server,omitempty"`
	Error       string `json:"error,omitempty"`
}

// NodeNATProfile bundles the agent's latest IPv4 and IPv6 NAT/network-type probe.
type NodeNATProfile struct {
	ProbedAt string          `json:"probed_at"`
	IPv4     *NATFamilyProbe `json:"ipv4,omitempty"`
	IPv6     *NATFamilyProbe `json:"ipv6,omitempty"`
}

// HostSpecs describes slowly-changing node hardware, OS, and kernel network
// settings reported alongside agent heartbeats.
type HostSpecs struct {
	CPUModel       string `json:"cpu_model,omitempty"`
	CPUCores       int    `json:"cpu_cores,omitempty"`
	MemTotalBytes  uint64 `json:"mem_total_bytes,omitempty"`
	SwapTotalBytes uint64 `json:"swap_total_bytes,omitempty"`
	DiskTotalBytes uint64 `json:"disk_total_bytes,omitempty"`
	Platform       string `json:"platform,omitempty"`
	KernelVersion  string `json:"kernel_version,omitempty"`
	Arch           string `json:"arch,omitempty"`
	Virtualization string `json:"virtualization,omitempty"`
	TCPCongestion  string `json:"tcp_congestion,omitempty"`
}

// SystemMetricsReport is a lightweight periodic node resource snapshot.
type SystemMetricsReport struct {
	NodeName         string  `json:"node_name,omitempty"`
	ObservedAt       string  `json:"observed_at"`
	CPUPercent       float64 `json:"cpu_percent"`
	MemUsedBytes     uint64  `json:"mem_used_bytes"`
	MemTotalBytes    uint64  `json:"mem_total_bytes"`
	SwapUsedBytes    uint64  `json:"swap_used_bytes"`
	SwapTotalBytes   uint64  `json:"swap_total_bytes"`
	DiskUsedBytes    uint64  `json:"disk_used_bytes"`
	DiskTotalBytes   uint64  `json:"disk_total_bytes"`
	Load1            float64 `json:"load1"`
	Load5            float64 `json:"load5"`
	Load15           float64 `json:"load15"`
	UptimeSeconds    uint64  `json:"uptime_seconds"`
	NetRxBytesPerSec float64 `json:"net_rx_bytes_per_sec"`
	NetTxBytesPerSec float64 `json:"net_tx_bytes_per_sec"`
	TCPConnections   int     `json:"tcp_connections"`
	UDPConnections   int     `json:"udp_connections"`
	SingBoxRSSBytes  uint64  `json:"sing_box_rss_bytes"`
	SingBoxFDs       int     `json:"sing_box_fds"`
	SingBoxFDLimit   uint64  `json:"sing_box_fd_limit"`
}

// NodeOperationClaimRequest is sent by an authenticated agent. Supplying the
// current operation and lease lets a restarted agent reclaim the same attempt
// instead of creating a second executor.
type NodeOperationClaimRequest struct {
	Capabilities       []string `json:"capabilities"`
	CurrentOperationID string   `json:"current_operation_id,omitempty"`
	LeaseToken         string   `json:"lease_token,omitempty"`
	WaitSeconds        int      `json:"wait_seconds,omitempty"`
}

type NodeOperationAssignment struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"`
	Payload         json.RawMessage `json:"payload"`
	Attempt         int64           `json:"attempt"`
	LeaseToken      string          `json:"lease_token"`
	LeaseExpiresAt  string          `json:"lease_expires_at"`
	CancelRequested bool            `json:"cancel_requested"`
}

type NodeOperationLeaseRequest struct {
	LeaseToken string `json:"lease_token"`
	Attempt    int64  `json:"attempt"`
}

type NodeOperationLeaseResponse struct {
	LeaseExpiresAt  string `json:"lease_expires_at"`
	CancelRequested bool   `json:"cancel_requested"`
}

type NodeOperationEventReport struct {
	LeaseToken string          `json:"lease_token"`
	Attempt    int64           `json:"attempt"`
	Sequence   int64           `json:"sequence"`
	Status     string          `json:"status"`
	Phase      string          `json:"phase"`
	Message    string          `json:"message,omitempty"`
	Details    json.RawMessage `json:"details,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	ReportedAt string          `json:"reported_at,omitempty"`
}

// UpdateAsset is selected from the server's fixed release catalog. Node update
// APIs never accept a caller-provided URL; the agent only receives the resolved
// immutable asset plus its expected length and checksum.
type UpdateAsset struct {
	Component string `json:"component"`
	Version   string `json:"version"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
}

type NodeUpdatePayload struct {
	Release string       `json:"release"`
	Agent   *UpdateAsset `json:"agent,omitempty"`
	SingBox *UpdateAsset `json:"sing_box,omitempty"`
}

type TrafficReport struct {
	NodeName    string            `json:"node_name"`
	Sequence    int64             `json:"sequence"`
	AgentBootID string            `json:"agent_boot_id"`
	ReportedAt  string            `json:"reported_at"`
	Deltas      []TrafficDelta    `json:"deltas"`
	HostNetwork *HostNetworkDelta `json:"host_network,omitempty"`
}

type HostNetworkDelta struct {
	RxBytesDelta int64  `json:"rx_bytes_delta"`
	TxBytesDelta int64  `json:"tx_bytes_delta"`
	RxCounter    int64  `json:"rx_counter"`
	TxCounter    int64  `json:"tx_counter"`
	ObservedAt   string `json:"observed_at"`
}

type TrafficDelta struct {
	AuthName      string `json:"auth_name"`
	Direction     string `json:"direction"`
	RawBytesDelta int64  `json:"raw_bytes_delta"`
	CounterValue  int64  `json:"counter_value"`
	CounterEpoch  int64  `json:"counter_epoch"`
	ObservedAt    string `json:"observed_at"`
}
