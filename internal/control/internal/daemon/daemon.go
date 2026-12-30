// Daemon is the one that keeps memory and applies changes to the tunnel.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"slices"
	"time"

	"github.com/Yacin1102/Knoten/internal/control/internal/daemon/internal/wg"
	"github.com/Yacin1102/Knoten/internal/ipv6gen"
	"github.com/Yacin1102/Knoten/internal/state"
	"github.com/Yacin1102/Knoten/internal/keygen"
)

type request struct {
	change func(w *state.Want) error
	reply  chan error
}

type daemon struct {
	want         state.Want
	log          *log.Logger
	applyProblem quietLog

	request chan request
	show    chan chan state.View
	done    chan struct{}

	rt *wg.Runtime
}

func New(logger *log.Logger) (*daemon, error) {
	d := &daemon{
		log:     logger,
		request: make(chan request),
		show:    make(chan chan state.View),
		done:    make(chan struct{}),
		rt:      wg.NewRuntime(logger.Printf),
	}
	return d, nil
}

// Run keeps the tunnel matching the memory until ctx is cancelled.
func (d *daemon) Run(ctx context.Context) error {
	defer close(d.done)
	defer d.rt.CloseTunnel()

	var retry <-chan time.Time // nil: no retry pending

	// update makes the tunnel match the memory.
	update := func() error {
		err := func() error {
			if d.want.Machine.PrivateKey.IsZero() || d.want.Machine.Mesh == "" {
				d.rt.CloseTunnel() // not enough settings yet
				return nil
			}
			d.rt.DropDeadTunnel()
			if err := d.rt.EnsureTunnel(d.ifaceAddr(), d.want.Tunnel.MTU); err != nil {
				return err
			}
			ch, err := d.rt.Apply(d.TranslateToWg())
			if err != nil {
				return err
			}
			if ch.Added+ch.Updated+ch.Removed > 0 {
				d.log.Printf("%s: %d added, %d updated, %d removed", wg.TunnelName, ch.Added, ch.Updated, ch.Removed)
			}
			return nil
		}()

		retry = nil
		if err != nil {
			d.applyProblem.Printf(d.log, "could not update %s (will retry): %v", wg.TunnelName, err)
			retry = time.After(5 * time.Second)
			return err
		}
		d.applyProblem.Clear()
		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return nil

		case req := <-d.request:
			next := d.want.Clone()
			if err := req.change(&next); err != nil {
				req.reply <- err // nothing changed
				continue
			}
			d.want = next
			req.reply <- update()

		case reply := <-d.show:
			w := d.want.Clone()
			v := state.View{
				MachineInfo: state.MachineInfo{
					Name:          w.Machine.Name,
					Mesh:          w.Machine.Mesh,
					Subnet:        w.Machine.Subnet,
					AcceptSubnets: slices.Clone(w.Machine.AcceptSubnets),
				},
				Tunnel: w.Tunnel,
				Peers:  w.Peers,
			}
			if !w.Machine.PrivateKey.IsZero() {
				v.MachineInfo.PublicKey = w.Machine.PrivateKey.PublicKey()
				v.MachineInfo.Addr = d.ifaceAddr().Addr()
			}
			if live, err := d.rt.Status(); err == nil {
				v.PeerStatus = make(map[keygen.Key]state.PeerStatus, len(live))
				for k, s := range live {
					v.PeerStatus[k] = state.PeerStatus{
						PublicKey:     s.PublicKey,
						Endpoint:      s.Endpoint,
						LastHandshake: s.LastHandshake,
					}
				}
			}
			reply <- v

		case <-retry:
			update()

		case <-d.rt.TunnelStopped():
			update() // DropDeadTunnel forgets the dead tunnel, EnsureTunnel reopens it
		}
	}
}

// Do runs change on a copy of the memory. If change returns nil, the copy
// becomes the memory and the tunnel is updated before Do returns. If change
// returns an error, nothing changes.
func (d *daemon) Do(change func(w *state.Want) error) error {
	req := request{change: change, reply: make(chan error, 1)}
	select {
	case d.request <- req:
		return <-req.reply
	case <-d.done:
		return errors.New("the daemon has stopped")
	}
}

// Show returns a copy of the memory, without the private key.
func (d *daemon) Show() (state.View, error) {
	reply := make(chan state.View, 1)
	select {
	case d.show <- reply:
		return <-reply, nil
	case <-d.done:
		return state.View{}, errors.New("the daemon has stopped")
	}
}

// TranslateToWg translates the memory into what WireGuard needs.
func (d *daemon) TranslateToWg() wg.TunState {
	w := d.want
	tunState := wg.TunState{Interface: wg.Interface{PrivateKey: w.Machine.PrivateKey, ListenPort: w.Tunnel.ListenPort}}
	self := w.Machine.PrivateKey.PublicKey()
	keepalive := time.Duration(w.Tunnel.PersistentKeepalive) * time.Second

	for _, p := range w.Peers {
		if p.Blocked || p.PublicKey == self || !d.accepts(p.Subnet) {
			continue
		}
		addr := ipv6gen.Address(w.Machine.Mesh, p.Subnet, p.PublicKey)
		tunState.Peers = append(tunState.Peers, wg.Peer{
			Name:                p.Name,
			PublicKey:           p.PublicKey,
			AllowedIPs:          []netip.Prefix{netip.PrefixFrom(addr, 128)},
			Endpoint:            p.Endpoint,
			PersistentKeepalive: keepalive,
		})
	}
	return tunState
}

func (d *daemon) accepts(subnet string) bool {
	return subnet == d.want.Machine.Subnet ||
		slices.Contains(d.want.Machine.AcceptSubnets, "*") ||
		slices.Contains(d.want.Machine.AcceptSubnets, subnet)
}

// ifaceAddr is this machine's address with the mesh's prefix length, so every
// subnet of the mesh is routed into the tunnel.
func (d *daemon) ifaceAddr() netip.Prefix {
	m := d.want.Machine
	addr := ipv6gen.Address(m.Mesh, m.Subnet, m.PrivateKey.PublicKey())
	return netip.PrefixFrom(addr, ipv6gen.NetworkBits)
}

// network is the local /48 mesh prefix.
func (d *daemon) network() string {
	return d.ifaceAddr().Masked().String()
}

// quietLog logs a problem that comes back on every pass only once, and
// again only when the message changes or after Clear.
type quietLog struct {
	last string
}

func (q *quietLog) Printf(l *log.Logger, format string, args ...any) {
	if msg := fmt.Sprintf(format, args...); msg != q.last {
		l.Print(msg)
		q.last = msg
	}
}

// Clear forgets the last problem, so the next one is logged again.
func (q *quietLog) Clear() {
	q.last = ""
}

func ValidateListenPort(p int) error {
	if p < 1 || p > 65535 {
		return fmt.Errorf("listen port %d is out of range 1-65535", p)
	}

	return nil
}

func ValidateName(s string) error {
	if len(s) > 64 {
		return fmt.Errorf("name is %d characters, maximum is 64", len(s))
	}

	for _, r := range s {
		if r < 32 || r == 127 {
			return errors.New("name contains a control character")
		}
	}

	return nil
}
