package models

// ClusterConfiguration holds cluster configuration environment.
// swagger:model ClusterConfiguration
type ClusterConfiguration struct {
	// ClusterEgressIps List of egress IPs for the cluster. Can be used for whitelisting in external services.
	ClusterEgressIps []string `json:"clusterEgressIps"`

	// ClusterOidcIssuers List of OIDC issuers for the cluster. Can be used for configuring OIDC clients and setting up Federated Credentials.
	ClusterOidcIssuers []string `json:"clusterOidcIssuers"`

	// DNSZone The DNS zone configured for the cluster environment
	//
	// example: qa.radix.equinor.com
	DNSZone string `json:"dnsZone"`

	// ClusterName The name of the cluster
	//
	// example: weekly-40
	ClusterName string `json:"clusterName"`

	// Runtime The architectures and node types available for components and jobs in the cluster
	Runtime RuntimeConfiguration `json:"runtime"`
}

// RuntimeConfiguration describes the runtime options available for components and jobs.
// swagger:model RuntimeConfiguration
type RuntimeConfiguration struct {
	// DefaultArchitecture The architecture used when neither architecture nor node type is specified. Empty if no default is configured.
	//
	// example: amd64
	DefaultArchitecture string `json:"defaultArchitecture"`

	// Architectures Sorted list of architectures available in the cluster
	//
	// example: ["amd64", "arm64"]
	Architectures []string `json:"architectures"`

	// NodeTypes List of node types available in the cluster, sorted by their unique name
	NodeTypes []NodeType `json:"nodeTypes"`
}

// NodeType describes a node type available in the cluster.
// swagger:model NodeType
type NodeType struct {
	// Name The unique name of the node type, used as runtime.nodeType in radixconfig.yaml
	//
	// example: gpu-nvidia-v1
	Name string `json:"name"`

	// Architecture The architecture of the node type
	//
	// example: amd64
	Architecture string `json:"architecture"`

	// Description A human readable description of the node type
	//
	// example: Nvidia GPU node
	Description string `json:"description"`
}
