package networkrelay

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
)

const (
	packetFrameTicket byte = 'T'
	packetFrameData   byte = 'D'
)

// PacketSender delivers one opaque datagram frame to a peer address.
type PacketSender func(peer string, payload []byte) error

// PacketRelay pairs UDP peers by verified ticket and forwards opaque datagrams
// between them. Each datagram starts with a one-byte frame kind.
type PacketRelay struct {
	verifier *TicketVerifier
	limiter  *PairLimiter
	mu       sync.Mutex
	pending  map[string]*packetPeer
	sessions map[string]packetSession
}

type packetPeer struct {
	peer   string
	ticket RelayTicket
}

type packetSession struct {
	pairKey string
	partner string
}

// NewPacketRelay assembles a UDP frame relay.
func NewPacketRelay(verifier *TicketVerifier, limiter *PairLimiter) (*PacketRelay, error) {
	if verifier == nil || limiter == nil {
		return nil, fmt.Errorf("relay requires a ticket verifier and pair limiter")
	}
	return &PacketRelay{verifier: verifier, limiter: limiter, pending: map[string]*packetPeer{}, sessions: map[string]packetSession{}}, nil
}

// HandlePacket processes one datagram from a peer address. Ticket frames bind
// the peer; data frames are forwarded to the paired address.
func (p *PacketRelay) HandlePacket(from string, data []byte, send PacketSender) error {
	if len(data) < 2 || send == nil {
		return fmt.Errorf("relay packet is invalid")
	}
	switch data[0] {
	case packetFrameTicket:
		return p.handleTicket(from, data[1:])
	case packetFrameData:
		return p.handleData(from, data[1:], send)
	default:
		return fmt.Errorf("relay packet kind is invalid")
	}
}

func (p *PacketRelay) handleTicket(from string, raw []byte) error {
	ticket, err := p.verifier.Verify(raw)
	if err != nil {
		return err
	}
	if err := ticket.requireTransport(TransportUDP); err != nil {
		return err
	}
	pairKey := ticket.pairKey()
	if err := p.limiter.Admit(pairKey); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, exists := p.sessions[from]; exists {
		if existing.pairKey == pairKey {
			return nil
		}
		return fmt.Errorf("%w: address already bound", ErrPairMismatch)
	}
	pending, exists := p.pending[pairKey]
	if !exists {
		p.pending[pairKey] = &packetPeer{peer: from, ticket: ticket}
		return nil
	}
	if pending.peer == from {
		return nil
	}
	if err := ValidatePair(pending.ticket, ticket); err != nil {
		delete(p.pending, pairKey)
		return err
	}
	delete(p.pending, pairKey)
	p.sessions[from] = packetSession{pairKey: pairKey, partner: pending.peer}
	p.sessions[pending.peer] = packetSession{pairKey: pairKey, partner: from}
	return nil
}

func (p *PacketRelay) handleData(from string, payload []byte, send PacketSender) error {
	p.mu.Lock()
	session, exists := p.sessions[from]
	p.mu.Unlock()
	if !exists {
		return fmt.Errorf("%w: data before handshake", ErrPairMismatch)
	}
	if err := p.limiter.Take(session.pairKey, len(payload)); err != nil {
		return err
	}
	frame := make([]byte, len(payload)+1)
	frame[0] = packetFrameData
	copy(frame[1:], payload)
	return send(session.partner, frame)
}

// UDPTransport adapts a bound UDP socket to the packet relay.
type UDPTransport struct {
	conn *net.UDPConn
}

// NewUDPTransport wraps a bound UDP socket.
func NewUDPTransport(conn *net.UDPConn) (*UDPTransport, error) {
	if conn == nil {
		return nil, fmt.Errorf("udp transport requires a connection")
	}
	return &UDPTransport{conn: conn}, nil
}

// Serve reads datagrams until the socket closes or the context is canceled.
func (u *UDPTransport) Serve(ctx context.Context, relay *PacketRelay) error {
	buffer := make([]byte, 64<<10)
	for {
		count, address, err := u.conn.ReadFromUDPAddrPort(buffer)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		payload := make([]byte, count)
		copy(payload, buffer[:count])
		go u.dispatch(relay, address, payload)
	}
}

func (u *UDPTransport) dispatch(relay *PacketRelay, address netip.AddrPort, payload []byte) {
	_ = relay.HandlePacket(address.String(), payload, func(peer string, packet []byte) error {
		target, err := netip.ParseAddrPort(peer)
		if err != nil {
			return err
		}
		_, err = u.conn.WriteToUDPAddrPort(packet, target)
		return err
	})
}
