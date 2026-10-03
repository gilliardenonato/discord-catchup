package catchup

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// Discord's local IPC framing: a 4-byte little-endian opcode, a 4-byte
// little-endian payload length, then the JSON payload itself.
const (
	opHandshake = uint32(0)
	opFrame     = uint32(1)
	opClose     = uint32(2)
	opPing      = uint32(3)
	opPong      = uint32(4)
)

// maxFrameLength caps how much readFrame will allocate for a single
// payload. The length field comes straight off the wire, so without a cap
// a corrupted or malicious header claiming a multi-gigabyte payload would
// make readFrame allocate that much memory before validating anything
// else. 16 MiB is generous for any real Discord RPC payload.
const maxFrameLength = 16 * 1024 * 1024

// handshakeTimeout bounds the initial opcode-0 handshake, which is purely
// local IPC with no human interaction expected, so it should resolve
// almost instantly.
const handshakeTimeout = 15 * time.Second

// commandTimeout bounds Command, which can carry an AUTHORIZE request that
// waits on the user clicking approve in Discord's own popup, so it needs
// more room than the handshake. ReadDispatch has no timeout at all: once
// subscribed, it's meant to block indefinitely waiting for the next real
// Discord message.
const commandTimeout = 2 * time.Minute

type Client struct {
	conn io.ReadWriteCloser
}

func NewClient(conn io.ReadWriteCloser) *Client {
	return &Client{conn: conn}
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) writeFrame(op uint32, payload []byte) error {
	header := make([]byte, 8)
	binary.LittleEndian.PutUint32(header[0:4], op)
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))
	if _, err := c.conn.Write(header); err != nil {
		return fmt.Errorf("write frame header: %w", err)
	}
	if _, err := c.conn.Write(payload); err != nil {
		return fmt.Errorf("write frame payload: %w", err)
	}
	return nil
}

// readFrame blocks until a full frame arrives and returns its opcode and
// raw JSON payload.
func (c *Client) readFrame() (uint32, []byte, error) {
	header := make([]byte, 8)
	if _, err := io.ReadFull(c.conn, header); err != nil {
		return 0, nil, fmt.Errorf("read frame header: %w", err)
	}
	op := binary.LittleEndian.Uint32(header[0:4])
	length := binary.LittleEndian.Uint32(header[4:8])
	if length > maxFrameLength {
		return 0, nil, fmt.Errorf("frame payload too large (%d bytes, max %d)", length, maxFrameLength)
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(c.conn, payload); err != nil {
			return 0, nil, fmt.Errorf("read frame payload: %w", err)
		}
	}
	return op, payload, nil
}

func newNonce() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Handshake performs opcode-0 handshake and waits for the DISPATCH/READY
// event Discord sends back on success.
func (c *Client) Handshake(clientID string) (map[string]any, error) {
	payload, err := json.Marshal(map[string]any{
		"v":         1,
		"client_id": clientID,
	})
	if err != nil {
		return nil, err
	}
	if err := c.writeFrame(opHandshake, payload); err != nil {
		return nil, err
	}

	// Discord Desktop not responding would otherwise block this forever;
	// closing the connection on timeout unblocks the pending readFrame
	// with an error.
	timer := time.AfterFunc(handshakeTimeout, func() { c.conn.Close() })
	defer timer.Stop()

	op, resp, err := c.readFrame()
	if err != nil {
		return nil, fmt.Errorf("waiting for READY after handshake: %w", err)
	}
	if op == opClose {
		return nil, fmt.Errorf("discord closed the connection during handshake: %s", string(resp))
	}

	var msg map[string]any
	if err := json.Unmarshal(resp, &msg); err != nil {
		return nil, fmt.Errorf("decode handshake response %q: %w", string(resp), err)
	}
	if evt, _ := msg["evt"].(string); evt != "READY" {
		return nil, fmt.Errorf("expected DISPATCH/READY, got: %s", string(resp))
	}
	return msg, nil
}

// Command sends a FRAME-opcode command and blocks until the matching nonce
// comes back. Only safe to use before any SUBSCRIBE is active, since
// unrelated DISPATCH events would otherwise be swallowed here.
func (c *Client) Command(cmd string, args map[string]any, evt string) (map[string]any, error) {
	nonce := newNonce()
	req := map[string]any{
		"cmd":   cmd,
		"args":  args,
		"nonce": nonce,
	}
	if evt != "" {
		req["evt"] = evt
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := c.writeFrame(opFrame, payload); err != nil {
		return nil, err
	}

	// Covers the whole wait, not just one readFrame: SUBSCRIBE/GET_GUILDS/
	// etc. should come back fast, and AUTHORIZE (which waits on the user
	// clicking approve in Discord's popup) gets the same generous ceiling
	// rather than hanging forever if the popup is missed or Discord hangs.
	timer := time.AfterFunc(commandTimeout, func() { c.conn.Close() })
	defer timer.Stop()

	for {
		op, resp, err := c.readFrame()
		if err != nil {
			return nil, fmt.Errorf("waiting for response to %s: %w", cmd, err)
		}
		if op == opClose {
			return nil, fmt.Errorf("discord closed the connection responding to %s: %s", cmd, string(resp))
		}
		var msg map[string]any
		if err := json.Unmarshal(resp, &msg); err != nil {
			return nil, fmt.Errorf("decode response to %s (%q): %w", cmd, string(resp), err)
		}
		if n, _ := msg["nonce"].(string); n == nonce {
			if evtField, _ := msg["evt"].(string); evtField == "ERROR" {
				return msg, fmt.Errorf("%s returned RPC error: %s", cmd, string(resp))
			}
			return msg, nil
		}
		// Frame belonged to something else (a DISPATCH we're not subscribed
		// to yet, etc). Ignore and keep waiting for our nonce.
	}
}

// ReadDispatch blocks for the next raw frame, meant for use after SUBSCRIBE
// once we're just listening for DISPATCH events.
func (c *Client) ReadDispatch() (map[string]any, error) {
	op, resp, err := c.readFrame()
	if err != nil {
		return nil, err
	}
	if op == opClose {
		return nil, fmt.Errorf("discord closed the connection: %s", string(resp))
	}
	var msg map[string]any
	if err := json.Unmarshal(resp, &msg); err != nil {
		return nil, fmt.Errorf("decode dispatch (%q): %w", string(resp), err)
	}
	return msg, nil
}
