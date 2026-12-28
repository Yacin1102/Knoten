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

// AddPeers adds peers, replacing an existing peer when its public key matches.
func AddPeers(d Daemon, peers ...state.Peer) error {
	if len(peers) == 0 {
		return nil
	}
	peers = slices.Clone(peers)
	for _, peer := range peers {
		if peer.PublicKey.IsZero() {
			return fmt.Errorf("peer %q has no public key", peer.Name)
		}
	}

	return d.Do(func(w *state.Want) error {
		positions := make(map[key.Key]int, len(w.Peers))
		for i, peer := range w.Peers {
			positions[peer.PublicKey] = i
		}
		for _, peer := range peers {
			if i, ok := positions[peer.PublicKey]; ok {
				w.Peers[i] = peer
				continue
			}
			positions[peer.PublicKey] = len(w.Peers)
			w.Peers = append(w.Peers, peer)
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

// SyncPeers makes the synced peers match list. Manual peers (Sync false)
// are never touched, even if list contains the same key.
func SyncPeers(d Daemon, list ...state.Peer) error {
	list = slices.Clone(list)
	return d.Do(func(w *state.Want) error {
		out := w.Peers[:0:0]
		seen := make(map[key.Key]bool, len(w.Peers)+len(list))

		for _, p := range w.Peers { // keep yours, remember their keys
			if !p.Sync {
				out = append(out, p)
				seen[p.PublicKey] = true
			}
		}
		for _, p := range list { // the server's, minus yours and duplicates
			if p.PublicKey.IsZero() || seen[p.PublicKey] {
				continue
			}
			seen[p.PublicKey] = true
			p.Sync = true
			out = append(out, p)
		}
		w.Peers = out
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
