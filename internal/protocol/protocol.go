// Package protocol defines the JSON messages a member and its coordinator
// exchange, over the WireGuard tunnel.
package protocol

const PathSync = "/v3/sync"

const DefaultSyncIntervalSeconds = 30

const Port = 51821 // TCP, on the coordinator's mesh address only

// SyncRequest is what a member tells its coordinator.
type SyncRequest struct {
	Name string `json:"name"` // the member's own name, announced to the others
}

// Peer is one member the coordinator shares.
type Peer struct {
	PublicKey string `json:"public_key"`
	Name      string `json:"name"`
	Subnet    string `json:"subnet"`
	Endpoint  string `json:"endpoint"` // as the coordinator's WireGuard sees it
}

// SyncResponse is the coordinator's answer.
type SyncResponse struct {
	Peers               []Peer `json:"peers"`
	SyncIntervalSeconds int    `json:"sync_interval_seconds"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}




const PathSubnet = "/v3/subnet"

// SubnetRequest asks the coordinator to move the member to a new subnet.
// Members can decide to do this themselves, 
// but they should request to the coord first if they want the connection to persist 
// because IPs are derived from the subnet too.
type SubnetRequest struct {
	Subnet string `json:"subnet"`
}

// SubnetResponse says what the coordinator decided.
type SubnetResponse struct {
	Status string `json:"status"` // "accepted", "pending" or "denied"
	Reason string `json:"reason,omitempty"`
}