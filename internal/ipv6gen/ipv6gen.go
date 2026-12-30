// Package ip6gen gives machines their tunnel addresses and decides which
// subnets are accepted. An address depends only on the mesh name, the subnet
// name and the public key, so a machine can compute any peer's address from
// the peer's key and subnet.
//
// The default subnet, "global", is 0000 instead of a hash.
package ipv6gen

import (
	"crypto/sha256"
	"net/netip"

	"github.com/Yacin1102/Knoten/internal/keygen"
)

// NetworkBits is the length of the part every machine in a mesh shares.
const NetworkBits = 48

// AllSubnets in accept_subnets accepts every subnet.
const AllSubnets = "*"

// DefaultSubnet is the subnet setup gives when none is entered. Its part of
// the address is 0000.
const DefaultSubnet = "global"

// Address returns the address of the machine with public key pub in subnet of mesh.
func Address(mesh, subnet string, pub keygen.Key) netip.Addr {
	m := sha256.Sum256(append([]byte("knoten-mesh:"), mesh...))
	h := sha256.Sum256(append([]byte("knoten-host:"), pub[:]...))

	var a [16]byte
	a[0] = 0xfd
	copy(a[1:6], m[:5])
	if subnet != DefaultSubnet { // the default subnet stays 0000
		s := sha256.Sum256(append([]byte("knoten-subnet:"), subnet...))
		copy(a[6:8], s[:2])
	}
	copy(a[8:], h[:8])
	return netip.AddrFrom16(a)
}
