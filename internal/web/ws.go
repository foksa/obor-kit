package web

// ws.go: the server side of a WebSocket (RFC 6455), as much of it as the terminal view needs: the opening handshake,
// a client's masked frames (text, binary, continuations, ping, close) and the server's unmasked ones. No extension
// and no subprotocol is offered.

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The opcodes of RFC 6455 section 5.2.
const (
	wsContinuation = 0x0
	wsText         = 0x1
	wsBinary       = 0x2
	wsClose        = 0x8
	wsPing         = 0x9
	wsPong         = 0xA
)

// wsGUID is RFC 6455's key suffix for Sec-WebSocket-Accept.
const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// wsMaxMessage is the largest message a client may send: typed keys and pastes, never more.
const wsMaxMessage = 1 << 20

// wsWriteWait bounds one frame's write: a peer that reads nothing for that long (a phone asleep, a link gone with
// the send buffer full) ends the connection.
const wsWriteWait = 10 * time.Second

// wsCloseWait bounds the close frame's write.
const wsCloseWait = time.Second

// wsConn is one accepted WebSocket. writeWait bounds each frame's write (wsWriteWait; a test shortens it).
type wsConn struct {
	c         net.Conn
	r         *bufio.Reader
	wmu       sync.Mutex
	writeWait time.Duration
	pong      atomic.Int64 // when the client's last pong came (UnixNano; 0: none yet)
}

// pongSince: a pong came from the client at t or after (the answer to a ping sent at t).
func (ws *wsConn) pongSince(t time.Time) bool {
	return ws.pong.Load() >= t.UnixNano()
}

// wsUpgrade: r asks to open a WebSocket (a GET with Upgrade: websocket).
func wsUpgrade(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// headerHas: header name's comma list holds token (case does not matter).
func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, t := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(t), token) {
				return true
			}
		}
	}
	return false
}

// wsAccept is the opening handshake's answer: 101 with Sec-WebSocket-Accept, the connection hijacked. A request that
// is no version 13 WebSocket handshake is refused with 400 and its reason.
func wsAccept(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	key := r.Header.Get("Sec-WebSocket-Key")
	switch {
	case !wsUpgrade(r) || !headerHas(r.Header, "Connection", "upgrade"):
		return nil, errors.New("not a WebSocket handshake (Upgrade: websocket, Connection: Upgrade)")
	case r.Header.Get("Sec-WebSocket-Version") != "13":
		w.Header().Set("Sec-WebSocket-Version", "13")
		return nil, errors.New("WebSocket version " + r.Header.Get("Sec-WebSocket-Version") + " (only 13)")
	case key == "":
		return nil, errors.New("no Sec-WebSocket-Key")
	}
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return nil, fmt.Errorf("the connection cannot be taken over: %w", err)
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	_ = c.SetDeadline(time.Time{})
	head := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
		base64.StdEncoding.EncodeToString(sum[:]) + "\r\n\r\n"
	if _, err := rw.WriteString(head); err != nil {
		c.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		c.Close()
		return nil, err
	}
	return &wsConn{c: c, r: rw.Reader, writeWait: wsWriteWait}, nil
}

// write sends one unmasked frame with FIN set, within writeWait: a write that does not finish in time, or fails,
// closes the connection (a frame cut short leaves nothing more to send on it).
func (ws *wsConn) write(op byte, payload []byte) error {
	h := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		h = append(h, byte(n))
	case n <= 0xFFFF:
		h = append(h, 126, byte(n>>8), byte(n))
	default:
		h = binary.BigEndian.AppendUint64(append(h, 127), uint64(n))
	}
	ws.wmu.Lock()
	defer ws.wmu.Unlock()
	return ws.send(append(h, payload...), ws.writeWait)
}

// send writes b within wait (0: no bound), closing the connection when that fails (ws.wmu held).
func (ws *wsConn) send(b []byte, wait time.Duration) error {
	if wait > 0 {
		_ = ws.c.SetWriteDeadline(time.Now().Add(wait))
	}
	_, err := ws.c.Write(b)
	if err != nil {
		ws.c.Close()
	}
	return err
}

// close sends a close frame with code and reason (within wsCloseWait), then closes the connection. It never waits
// behind another write: while one holds the socket (a peer that reads nothing), the connection is closed without the
// frame, which ends that write too.
func (ws *wsConn) close(code int, reason string) {
	p := binary.BigEndian.AppendUint16(nil, uint16(code))
	if len(reason) > 123 {
		reason = reason[:123]
	}
	if ws.wmu.TryLock() {
		_ = ws.send(append([]byte{0x80 | wsClose, byte(len(p) + len(reason))}, append(p, reason...)...), wsCloseWait)
		ws.wmu.Unlock()
	}
	ws.c.Close()
}

// frame reads one frame: FIN, opcode and the unmasked payload. A client frame must be masked (section 5.1).
func (ws *wsConn) frame() (fin bool, op byte, payload []byte, err error) {
	var h [2]byte
	if _, err := io.ReadFull(ws.r, h[:]); err != nil {
		return false, 0, nil, err
	}
	fin, op = h[0]&0x80 != 0, h[0]&0x0F
	if h[0]&0x70 != 0 {
		return false, 0, nil, errors.New("a frame with reserved bits set")
	}
	if h[1]&0x80 == 0 {
		return false, 0, nil, errors.New("an unmasked client frame")
	}
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(ws.r, b[:]); err != nil {
			return false, 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(ws.r, b[:]); err != nil {
			return false, 0, nil, err
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if n > wsMaxMessage {
		return false, 0, nil, fmt.Errorf("a frame of %d bytes, over %d", n, wsMaxMessage)
	}
	var mask [4]byte
	if _, err := io.ReadFull(ws.r, mask[:]); err != nil {
		return false, 0, nil, err
	}
	payload = make([]byte, n)
	if _, err := io.ReadFull(ws.r, payload); err != nil {
		return false, 0, nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	return fin, op, payload, nil
}

// read is the client's next message (text or binary), its continuations joined: a ping is answered with a pong on
// the way, a pong is noted (pongSince), a close is answered and ends the read with io.EOF.
func (ws *wsConn) read() (op byte, msg []byte, err error) {
	for {
		fin, fop, payload, err := ws.frame()
		if err != nil {
			return 0, nil, err
		}
		switch fop {
		case wsPing:
			if err := ws.write(wsPong, payload); err != nil {
				return 0, nil, err
			}
			continue
		case wsPong:
			ws.pong.Store(time.Now().UnixNano())
			continue
		case wsClose:
			ws.close(1000, "")
			return 0, nil, io.EOF
		case wsText, wsBinary:
			if op != 0 {
				return 0, nil, errors.New("a new message inside a fragmented one")
			}
			op = fop
		case wsContinuation:
			if op == 0 {
				return 0, nil, errors.New("a continuation with no message")
			}
		default:
			return 0, nil, fmt.Errorf("opcode %#x", fop)
		}
		if len(msg)+len(payload) > wsMaxMessage {
			return 0, nil, fmt.Errorf("a message over %d bytes", wsMaxMessage)
		}
		msg = append(msg, payload...)
		if fin {
			return op, msg, nil
		}
	}
}
