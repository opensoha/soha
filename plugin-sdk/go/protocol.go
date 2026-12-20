// Package pluginsdk implements Soha's private subprocess plugin protocol.
package pluginsdk

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"slices"
	"sync"
	"time"
)

const (
	Protocol          = "soha.plugin-rpc/v1"
	ProtocolMajor     = 1
	LaunchSecretBytes = 32
	MaxChunkBytes     = 32 << 10
	MaxMetadataBytes  = 64 << 10
	MaxStreams        = 64

	maxFrameBytes      = 96 << 10
	handshakeTimeout   = 5 * time.Second
	writeTimeout       = 5 * time.Second
	defaultCallTimeout = 5 * time.Minute
	maxCallTimeout     = 24 * time.Hour
)

type Slot string

const (
	SlotStorageDriver            Slot = "storage.driver"
	SlotAIAuthProvider           Slot = "ai.auth-provider"
	SlotObserveSignalProvider    Slot = "observe.signal-provider"
	SlotIdentityCredentialBroker Slot = "identity.credential-broker"
	SlotNetworkProxyEngine       Slot = "network.proxy-engine"
	SlotCollaborationProvider    Slot = "collaboration.provider"
)

type Identity struct {
	PluginID      string   `json:"pluginId"`
	Version       string   `json:"version"`
	ProtocolMajor int      `json:"protocolMajor"`
	Slots         []Slot   `json:"slots"`
	Capabilities  []string `json:"capabilities"`
}

type Code string

func (c Code) Error() string { return string(c) }

const (
	ErrBootstrap      Code = "invalid_bootstrap"
	ErrHandshake      Code = "handshake_failed"
	ErrProtocol       Code = "protocol_error"
	ErrClosed         Code = "channel_closed"
	ErrDraining       Code = "draining"
	ErrBusy           Code = "busy"
	ErrInvalidRequest Code = "invalid_request"
	ErrActionDenied   Code = "action_denied"
	ErrActionFailed   Code = "action_failed"
	ErrCanceled       Code = "canceled"
	ErrDeadline       Code = "deadline_exceeded"
)

var (
	pluginIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*\.[a-z0-9][a-z0-9._-]*$`)
	versionPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,127}$`)
	namePattern     = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9._-]{0,127}$`)
)

func (id Identity) validate() bool {
	if len(id.PluginID) > 255 || !pluginIDPattern.MatchString(id.PluginID) ||
		!versionPattern.MatchString(id.Version) || id.ProtocolMajor != ProtocolMajor ||
		len(id.Slots) > 6 || len(id.Capabilities) > MaxStreams {
		return false
	}
	for i, slot := range id.Slots {
		switch slot {
		case SlotStorageDriver, SlotAIAuthProvider, SlotObserveSignalProvider, SlotIdentityCredentialBroker, SlotNetworkProxyEngine, SlotCollaborationProvider:
		default:
			return false
		}
		if slices.Contains(id.Slots[:i], slot) {
			return false
		}
	}
	for i, capability := range id.Capabilities {
		if !namePattern.MatchString(capability) || slices.Contains(id.Capabilities[:i], capability) {
			return false
		}
	}
	return true
}

func (id Identity) equal(other Identity) bool {
	return id.PluginID == other.PluginID && id.Version == other.Version &&
		id.ProtocolMajor == other.ProtocolMajor && sameSet(id.Slots, other.Slots) &&
		sameSet(id.Capabilities, other.Capabilities)
}

func sameSet[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for _, item := range a {
		if !slices.Contains(b, item) {
			return false
		}
	}
	return true
}

type frame struct {
	Kind     string          `json:"kind"`
	ID       uint64          `json:"id,omitempty"`
	Name     string          `json:"name,omitempty"`
	Meta     json.RawMessage `json:"meta,omitempty"`
	Data     []byte          `json:"data,omitempty"`
	Timeout  time.Duration   `json:"timeoutNanos,omitempty"`
	Protocol string          `json:"protocol,omitempty"`
	Identity *Identity       `json:"identity,omitempty"`
	Secret   []byte          `json:"secret,omitempty"`
	Code     Code            `json:"code,omitempty"`
}

type wire struct {
	conn    net.Conn
	writeMu sync.Mutex
}

func (w *wire) read() (frame, error) {
	var header [4]byte
	if _, err := io.ReadFull(w.conn, header[:]); err != nil {
		return frame{}, err
	}
	n := binary.BigEndian.Uint32(header[:])
	if n == 0 || n > maxFrameBytes {
		return frame{}, ErrProtocol
	}
	raw := make([]byte, n)
	defer clear(raw)
	if _, err := io.ReadFull(w.conn, raw); err != nil {
		return frame{}, err
	}
	var f frame
	if err := decodeObject(raw, &f); err != nil || !f.valid() {
		return frame{}, ErrProtocol
	}
	return f, nil
}

func (w *wire) send(f frame) error {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(f); err != nil || body.Len() > maxFrameBytes {
		return ErrInvalidRequest
	}
	raw := body.Bytes()
	defer clear(raw)
	packet := binary.BigEndian.AppendUint32(make([]byte, 0, len(raw)+4), uint32(len(raw)))
	packet = append(packet, raw...)
	defer clear(packet)
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	if err := w.conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return ErrClosed
	}
	if n, err := w.conn.Write(packet); err != nil || n != len(packet) {
		_ = w.conn.Close()
		return ErrClosed
	}
	return nil
}

func decodeObject(raw []byte, dst any) error {
	body := bytes.TrimSpace(raw)
	if len(body) == 0 || body[0] != '{' || !json.Valid(body) {
		return ErrInvalidRequest
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}

func (f frame) valid() bool {
	switch f.Kind {
	case "hello", "welcome":
		return f.ID == 0 && f.Protocol == Protocol && f.Identity != nil &&
			f.Identity.validate() && f.Name == "" && f.Timeout == 0 &&
			len(f.Meta) == 0 && len(f.Data) == 0 && f.Code == "" && (f.Kind == "welcome" && len(f.Secret) == 0 ||
			f.Kind == "hello" && len(f.Secret) == LaunchSecretBytes)
	}
	if f.Protocol != "" || f.Identity != nil || len(f.Secret) != 0 || len(f.Meta) > MaxMetadataBytes {
		return false
	}
	if f.Kind != "open" && (f.Timeout != 0 || f.Name != "") ||
		f.Kind != "open" && f.Kind != "end" && len(f.Meta) != 0 ||
		f.Kind != "data" && len(f.Data) != 0 || f.Kind != "end" && f.Code != "" {
		return false
	}
	switch f.Kind {
	case "open":
		return f.ID != 0 && (f.Name == "" || namePattern.MatchString(f.Name)) &&
			f.Timeout > 0 && f.Timeout <= maxCallTimeout
	case "data":
		return f.ID != 0 && len(f.Data) > 0 && len(f.Data) <= MaxChunkBytes
	case "ack", "half", "cancel":
		return f.ID != 0
	case "end":
		return f.ID != 0 && (f.Code == "" || publicCode(f.Code)) && (f.Code == "" || len(f.Meta) == 0)
	case "drain", "drained":
		return f.ID == 0
	default:
		return false
	}
}

func publicCode(c Code) bool {
	switch c {
	case ErrDraining, ErrBusy, ErrInvalidRequest, ErrActionDenied, ErrActionFailed, ErrCanceled, ErrDeadline:
		return true
	default:
		return false
	}
}

func actionCode(err error) Code {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, context.Canceled):
		return ErrCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return ErrDeadline
	default:
		var code Code
		if errors.As(err, &code) && publicCode(code) {
			return code
		}
		return ErrActionFailed
	}
}

func codeError(code Code) error {
	switch code {
	case "":
		return nil
	case ErrCanceled:
		return context.Canceled
	case ErrDeadline:
		return context.DeadlineExceeded
	default:
		return code
	}
}
