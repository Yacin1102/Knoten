package state

import (
	"net/netip"
	"slices"
	"time"

	"github.com/Yacin1102/Knoten/internal/keygen"
)

// Peer is one machine this one may connect to.
type Peer struct {
	Name      string         // for people; wg ignores it
	PublicKey keygen.Key        // its identity, required by wg
	Subnet    string         // its subnet, part of its address
	Endpoint  netip.AddrPort // where to reach it; empty: wait for it to connect
	From      []keygen.Key      // coordinators that sent it, local flag

	CoordinatedByMe bool // I coordinate it, I answer it and share it, local flag
	CoordinatingMe  bool // It coordinates me, I ask it for peers, local flag
	Blocked         bool // Never in the tunnel, whoever sends it, local flag
}

type Tunnel struct {
	MTU                 int
	PersistentKeepalive int
	ListenPort          int
}

type Machine struct {
	PrivateKey    keygen.Key
	Name          string
	Mesh          string   // this machine's mesh; part of its address
	Subnet        string   // this machine's subnet; always accepted
	AcceptSubnets []string // other subnets whose peers it accepts ("*" for all)
}

// Want is the daemon's current desired state of the tunnel.
type Want struct {
	Tunnel  Tunnel
	Machine Machine
	Peers   []Peer
}

// MachineInfo is Machine as readers see it: no private key,
// plus the values computed from it.
type MachineInfo struct {
	Name          string
	PublicKey     keygen.Key    // computed from the private key
	Addr          netip.Addr // computed from mesh, subnet and key
	Mesh          string
	Subnet        string
	AcceptSubnets []string
}

// View is what Show returns: a copy of Want, without the private key.
type View struct {
	MachineInfo MachineInfo
	Tunnel      Tunnel
	Peers       []Peer
	PeerStatus      map[keygen.Key]PeerStatus
}

type PeerStatus struct {
	PublicKey     keygen.Key
	Endpoint      netip.AddrPort
	LastHandshake time.Time
}

type PeerWithIP struct {
	Peer
	IP netip.Addr
}

// Clone returns a copy of w that shares no memory with it.
func (w Want) Clone() Want {
	w.Machine.AcceptSubnets = slices.Clone(w.Machine.AcceptSubnets)
	w.Peers = slices.Clone(w.Peers)
	for i := range w.Peers {
		w.Peers[i].From = slices.Clone(w.Peers[i].From)
	}
	return w
}
