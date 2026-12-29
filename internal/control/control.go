// Package control provides focused operations for reading and changing daemon state.
package control

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/Yacin1102/Knoten/internal/ip6gen"
	"github.com/Yacin1102/Knoten/internal/key"
	"github.com/Yacin1102/Knoten/internal/state"
)

// Daemon is the part of the daemon API used by control operations.
type Daemon interface {
	Do(func(*state.Want) error) error
	Show() (state.View, error)
}

// PeerDetails is a peer plus its computed address.
type PeerDetails struct {
	state.Peer
	IP netip.Addr
}

func AddPeers(d Daemon, peers ...state.Peer) error {
	if len(peers) == 0 {
		return nil
	}
	peers = slices.Clone(peers)
	for i := range peers {
		if peers[i].PublicKey.IsZero() {
			return fmt.Errorf("peer %q has no public key", peers[i].Name)
		}
		peers[i].From = slices.Clone(peers[i].From) // memory must not share the caller's list
	}

	return d.Do(func(w *state.Want) error {
		pos := make(map[key.Key]int, len(w.Peers))
		for i, p := range w.Peers {
			pos[p.PublicKey] = i
		}
		for _, p := range peers {
			i, exists := pos[p.PublicKey]
			switch {
			case !exists:
				pos[p.PublicKey] = len(w.Peers)
				w.Peers = append(w.Peers, p)
			case len(p.From) == 0: // the user: overwrite
				w.Peers[i] = p
			case slices.Equal(w.Peers[i].From, p.From): // same coordinator: update
				w.Peers[i] = p
			} // otherwise: a local peer, or another coordinator's, so leave it
		}
		return nil
	})
}

// RemovePeers removes peers by public key. If any key is absent, no peers are removed.
func RemovePeers(d Daemon, publicKeys ...key.Key) error {
	if len(publicKeys) == 0 {
		return nil
	}
	return d.Do(func(w *state.Want) error {
		remove := make(map[key.Key]bool, len(publicKeys))
		for _, k := range publicKeys {
			remove[k] = true
		}

		kept := make([]state.Peer, 0, len(w.Peers))
		for _, p := range w.Peers {
			if remove[p.PublicKey] {
				delete(remove, p.PublicKey) // found
				continue
			}
			kept = append(kept, p)
		}

		if len(remove) > 0 { // keys never found
			var missing []string
			for k := range remove {
				missing = append(missing, k.String())
			}
			slices.Sort(missing)
			return fmt.Errorf("peers not found: %s", strings.Join(missing, ", "))
		}
		w.Peers = kept
		return nil
	})
}

func GetMachineSettings(d Daemon) (state.MachineInfo, error) {
	view, err := d.Show()
	return view.MachineInfo, err
}

func GetTunnelSettings(d Daemon) (state.Tunnel, error) {
	view, err := d.Show()
	return view.Tunnel, err
}

func GetMachinePeers(d Daemon) ([]PeerDetails, error) {
	view, err := d.Show()
	if err != nil {
		return nil, err
	}
	peers := make([]PeerDetails, len(view.Peers))
	for i, peer := range view.Peers {
		peers[i] = PeerDetails{
			Peer: peer,
			IP:   ip6gen.Address(view.MachineInfo.Mesh, peer.Subnet, peer.PublicKey),
		}
	}
	return peers, nil
}
