// Package control provides focused operations for reading and changing daemon state.
package control

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/Yacin1102/Knoten/internal/control/internal/daemon"
	"github.com/Yacin1102/Knoten/internal/ipv6gen"
	"github.com/Yacin1102/Knoten/internal/keygen"
	"github.com/Yacin1102/Knoten/internal/state"
)

// Daemon is the part of the daemon API used by control.
type Daemon interface {
	Run(ctx context.Context) error
	Do(func(*state.Want) error) error
	Show() (state.View, error)
}

type Control struct {
	d Daemon
}

// HighAvailability decides who may update a peer sent by coordinators.
// false: only the coordinator that sent it first (its From must match).
// true:  any of my coordinators; each one that sends it is added to its From.
const HighAvailability = false

// New() creates the daemon
func New(logger *log.Logger) (*Control, error) {
	d, err := daemon.New(logger)
	if err != nil {
		return nil, err
	}
	return &Control{d: d}, nil
}

// Run runs the daemon until ctx is cancelled.
func (c *Control) Run(ctx context.Context) error {
	return c.d.Run(ctx)
}

// AddPeers adds peers, or replaces them whole if they exist. Used by the user:
// each peer is stored exactly as given.
func (c *Control) AddPeersFromUser(peers ...state.Peer) error {
	if len(peers) == 0 {
		return nil
	}
	peers = slices.Clone(peers)
	for i := range peers {
		if peers[i].PublicKey.IsZero() {
			return fmt.Errorf("peer %q has no public key", peers[i].Name)
		}
		peers[i].From = slices.Clone(peers[i].From)
	}

	return c.d.Do(func(w *state.Want) error {
		pos := make(map[keygen.Key]int, len(w.Peers))
		for i, p := range w.Peers {
			pos[p.PublicKey] = i
		}
		for _, p := range peers {
			if i, exists := pos[p.PublicKey]; exists {
				w.Peers[i] = p
				continue
			}
			pos[p.PublicKey] = len(w.Peers)
			w.Peers = append(w.Peers, p)
		}
		return nil
	})
}

// AddPeersFromCoord adds peers sent by the coordinator coord. 
// For existing ones, only Name, Subnet and Endpoint change.
// Multiple coordinators may send the same peer, and each one's key is added to its From if HighAvailability is true.
func (c *Control) AddPeersFromCoord(coord keygen.Key, peers ...state.Peer) error {
	if len(peers) == 0 {
		return nil
	}
	peers = slices.Clone(peers)
	for i := range peers {
		if peers[i].PublicKey.IsZero() {
			return fmt.Errorf("peer %q has no public key", peers[i].Name)
		}
		peers[i].From = []keygen.Key{coord}
	}

	return c.d.Do(func(w *state.Want) error {
		pos := make(map[keygen.Key]int, len(w.Peers))
		for i, wp := range w.Peers {
			pos[wp.PublicKey] = i
		}
		for _, p := range peers {
			i, exists := pos[p.PublicKey]
			switch {
			case !exists:
				pos[p.PublicKey] = len(w.Peers)
				w.Peers = append(w.Peers, state.Peer{
					PublicKey: p.PublicKey,
					Name:      p.Name,
					Subnet:    p.Subnet,
					Endpoint:  p.Endpoint,
					From:      p.From,
				})
				continue
			case len(w.Peers[i].From) == 0: // FROM flag empty > added by the user > never touch
				continue
			case !HighAvailability:
				if !slices.Equal(w.Peers[i].From, p.From) { // not its owner
					continue
				}
			default: // HighAvailability: join From
				if !slices.Contains(w.Peers[i].From, coord) {
					w.Peers[i].From = append(w.Peers[i].From, coord)
				}
			}
			w.Peers[i].Name = p.Name
			w.Peers[i].Subnet = p.Subnet
			w.Peers[i].Endpoint = p.Endpoint
		}
		return nil
	})
}

// RemovePeers removes peers by public key. If any key is absent, no peers are removed It returns an error if any key is absent.
func (c *Control) RemovePeers(d Daemon, publicKeys ...keygen.Key) error {
	if len(publicKeys) == 0 {
		return nil
	}
	return d.Do(func(w *state.Want) error {
		remove := make(map[keygen.Key]bool, len(publicKeys))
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

func (c *Control) GetMachineSettings(d Daemon) (state.MachineInfo, error) {
	view, err := d.Show()
	return view.MachineInfo, err
}

func (c *Control) GetTunnelSettings(d Daemon) (state.Tunnel, error) {
	view, err := d.Show()
	return view.Tunnel, err
}

func (c *Control) GetMachinePeers() ([]state.PeerWithIP, error) {
	view, err := c.d.Show()
	if err != nil {
		return nil, err
	}
	peers := make([]state.PeerWithIP, len(view.Peers))
	for i, peer := range view.Peers {
		peers[i] = state.PeerWithIP{
			Peer: peer,
			IP:   ipv6gen.Address(view.MachineInfo.Mesh, peer.Subnet, peer.PublicKey),
		}
	}
	return peers, nil
}

func (c *Control) GetPeerStatus() (map[keygen.Key]state.PeerStatus, error) {
	view, err := c.d.Show()
	return view.PeerStatus, err
}

// SetPeerSubnet changes the subnet of the peer with this key.
func (c *Control) SetPeerSubnet(pub keygen.Key, subnet string) error {
	return c.d.Do(func(w *state.Want) error {
		for i := range w.Peers {
			if w.Peers[i].PublicKey == pub {
				w.Peers[i].Subnet = subnet
				return nil
			}
		}
		return fmt.Errorf("no peer with key %s", pub)
	})
}

// SetMachineSubnet changes this machine's subnet, locally only. Its address
// changes with it, so every link drops until peers learn the new subnet.
func (c *Control) SetMachineSubnet(name string) error {
	return c.d.Do(func(w *state.Want) error {
		w.Machine.Subnet = name
		return nil
	})
}
