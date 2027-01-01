package coord

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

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

type server struct {
	node Node
	mu   sync.Mutex
	seen map[keygen.Key]seenMember // only the server knows this
}

type seenMember struct {
	Name     string    // the name the member announced
	LastSeen time.Time // when it last asked
}

func newServer(node Node) *server {
	return &server{node: node, seen: map[keygen.Key]seenMember{}}
}

func (s *server) handleSync(w http.ResponseWriter, r *http.Request) {
	var req SyncRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	// The source address
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unknown caller address")
		return
	}
	src, err := netip.ParseAddr(host)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unknown caller address")
		return
	}

	peers, err := s.node.GetMachinePeers()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "not ready")
		return
	}

	// Check that the caller is a member of this coordinator.
	var caller keygen.Key
	for _, p := range peers {
		if p.IP == src && p.CoordinatedByMe {
			caller = p.PublicKey
			break
		}
	}
	if caller.IsZero() {
		writeError(w, http.StatusForbidden, "not a member of this coordinator")
		return
	}

	// Remember its name and when it asked.
	s.mu.Lock()
	s.seen[caller] = seenMember{Name: req.Name, LastSeen: time.Now()}
	names := make(map[keygen.Key]string, len(s.seen))
	for k, m := range s.seen {
		names[k] = m.Name
	}
	s.mu.Unlock()

	// Build the answer
	status, err := s.node.GetPeerStatus()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "not ready")
		return
	}
	resp := SyncResponse{SyncIntervalSeconds: DefaultSyncIntervalSeconds}
	for _, p := range peers {
		if !p.CoordinatedByMe || p.PublicKey == caller {
			continue
		}
		st, ok := status[p.PublicKey]
		if !ok || st.LastHandshake.IsZero() {
			continue // never connected to me, its subnet isn't proven yet
		}
		name := names[p.PublicKey]
		if name == "" {
			name = p.Name // fallback: the name my owner typed
		}
		peer := Peer{PublicKey: p.PublicKey.String(), Name: name, Subnet: p.Subnet}
		if st.Endpoint.IsValid() {
			peer.Endpoint = st.Endpoint.String()
		}
		resp.Peers = append(resp.Peers, peer)
	}

	// Send it.
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+PathSync, s.handleSync)
	return limitBody(mux)
}

const maxBodyBytes = 64 * 1024

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge,
				fmt.Sprintf("request body is larger than %d bytes", maxBodyBytes))
			return false
		}
		writeError(w, http.StatusBadRequest, "could not read the JSON body: "+err.Error())
		return false
	}
	if dec.More() {
		writeError(w, http.StatusBadRequest, "request body contains more than one JSON object")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, src any) {
	body, err := json.Marshal(src)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not encode the response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, ErrorResponse{Error: message})
}
