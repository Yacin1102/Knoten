package coord

import (
	"github.com/Yacin1102/Knoten/internal/keygen"
	"github.com/Yacin1102/Knoten/internal/state"
)

// Node is what coord needs from control.
type Node interface {
	GetMachineSettings() (state.MachineInfo, error)
	GetMachinePeers() ([]state.PeerWithIP, error)
	GetPeerStatus() (map[keygen.Key]state.PeerStatus, error)
	AddPeersFromServer(coord keygen.Key, peers ...state.Peer) error
}