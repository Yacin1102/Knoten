package dstate

import (
	"net/netip"

	"github.com/Yacin1102/Knoten/internal/key"
)

// Peer is one machine this one may connect to.
type Peer struct {
	Name      string         // for people; wg ignores it
	PublicKey key.Key        // its identity, required by wg
	Subnet    string         // its subnet, part of its address
	Endpoint  netip.AddrPort // where to reach it; empty: wait for it to connect
	Sync      bool           // true: the client may update or remove it
}

// Want is the daemon's current desired state of the tunnel.
type Want struct {
	Name                string
	ListenPort          int
	PersistentKeepalive int
	MTU                 int
	PrivateKey          key.Key

	Mesh          string   // This machine's mesh; it is used to compute the address.
	Subnet        string   // This machine's subnet, and the subnets whose peers it accepts ("*" for all).
	AcceptSubnets []string // When empty, only this machine's own subnet is accepted.

	Peers []Peer     // This machine's peers
	Pub   key.Key    // this machine's public key
	Addr  netip.Addr // this machine's address
}

// View is what Show returns: a copy of Want, without the private key.
type View struct {
	Name                string
	PublicKey           key.Key
	Address             netip.Addr
	Mesh                string
	Subnet              string
	AcceptSubnets       []string
	ListenPort          int
	PersistentKeepalive int
	MTU                 int
	Peers               []Peer
}
