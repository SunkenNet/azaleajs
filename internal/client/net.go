package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/crypto"
	"azaleajs/internal/protocol/conn"
	"azaleajs/internal/protocol/packetid"
	"azaleajs/internal/protocol/packets/common"
	"azaleajs/internal/protocol/packets/config"
	"azaleajs/internal/protocol/packets/handshake"
	"azaleajs/internal/protocol/packets/login"
	"azaleajs/internal/protocol/packets/status"
)

// DisconnectError is the server refusing the client during login.
type DisconnectError struct{ Reason chat.FormattedText }

func (e *DisconnectError) Error() string { return "disconnected: " + plain(e.Reason) }

func splitAddress(address string) (string, uint16, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return address, 25565, nil
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return "", 0, fmt.Errorf("bad port in %q: %w", address, err)
	}
	return host, uint16(port), nil
}

func (c *Client) dial(ctx context.Context) (*conn.Conn, error) {
	address := c.opts.Address
	if _, _, err := net.SplitHostPort(address); err != nil {
		address = net.JoinHostPort(address, "25565")
	}
	if c.opts.Dial != nil {
		nc, err := c.opts.Dial(ctx, address)
		if err != nil {
			return nil, err
		}
		return conn.New(nc), nil
	}
	return conn.Dial(ctx, address)
}

func (c *Client) handshakeTarget() (string, uint16, error) {
	host, port, err := splitAddress(c.opts.Address)
	if err != nil {
		return "", 0, err
	}
	if c.opts.ServerHost != "" {
		host = c.opts.ServerHost
	}
	if c.opts.ServerPort != 0 {
		port = c.opts.ServerPort
	}
	return host, port, nil
}

func writeTo(cn *conn.Conn, p common.Packet) error {
	payload, err := common.Marshal(p)
	if err != nil {
		return err
	}
	return cn.WritePacket(conn.Packet{ID: p.ID(), Payload: payload})
}

// login connects and runs the login state, on the calling goroutine so
// that encryption starts on the reading side at the right packet.
func (c *Client) login(ctx context.Context) (_ *conn.Conn, err error) {
	cn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { cn.Close() })
	defer stop()
	defer func() {
		if err != nil {
			cn.Close()
		}
	}()
	host, port, err := c.handshakeTarget()
	if err != nil {
		return nil, err
	}
	if err := writeTo(cn, &handshake.ServerboundIntention{ProtocolVersion: ProtocolVersion, Hostname: host, Port: port, Intention: handshake.IntentionLogin}); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.setState(packetid.Login)
	c.mu.Unlock()
	var threshold int32 = -1
	var session *crypto.Session
	if err := writeTo(cn, &login.ServerboundHello{Name: c.account.Username(), ProfileID: c.account.UUID()}); err != nil {
		return nil, err
	}
	for {
		raw, err := cn.ReadRaw()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		pk, err := conn.DecodePacket(raw)
		if err != nil {
			c.withLock(func() { c.emit(PacketReadErrorEvent{State: packetid.Login, Err: err}) })
			continue
		}
		p, err := decodeLenient(login.NewClientbound, packetid.Login, pk.ID, pk.Payload)
		if err != nil {
			c.withLock(func() { c.packetError(pk.ID, err) })
			continue
		}
		c.withLock(func() { c.emit(LoginPacketEvent{Packet: p}) })
		switch p := p.(type) {
		case *login.ClientboundKey:
			c.withLock(func() { c.emit(ReceiveHelloEvent{Packet: *p, Account: c.account}) })
			keys, err := c.authWithAccount(ctx, p)
			c.withLock(func() { c.authenticated = true })
			if err != nil {
				c.log.Error("error during authentication", "err", err)
				return nil, err
			}
			session = &keys
			if err := writeTo(cn, &login.ServerboundKey{ClientKey: keys.ClientKey, Signature: keys.Signature}); err != nil {
				return nil, err
			}
		case *login.ClientboundApplyOptions:
			// the answer goes out as the connection was; what follows it, both ways, has the options
			if err := writeTo(cn, &login.ServerboundOptionsApplied{}); err != nil {
				return nil, err
			}
			if p.Options&login.OptionEncryption != 0 {
				if session == nil {
					return nil, errors.New("the server turned encryption on before the keys were exchanged")
				}
				cn.SetEncryption(session.Inbound, session.Outbound)
			}
			if p.Options&login.OptionCompression != 0 {
				cn.SetCompressionThreshold(threshold)
			}
		case *login.ClientboundSetupCompression:
			threshold = p.CompressionThreshold
		case *login.ClientboundLoginDisconnect:
			c.withLock(func() { c.emit(DisconnectEvent{Reason: p.Reason}) })
			return nil, &DisconnectError{Reason: p.Reason}
		case *login.ClientboundCustomQuery:
			if err := writeTo(cn, &login.ServerboundCustomQueryAnswer{TransactionID: p.TransactionID}); err != nil {
				return nil, err
			}
		case *login.ClientboundCookieRequest:
			if err := writeTo(cn, &login.ServerboundCookieResponse{Key: p.Key}); err != nil {
				return nil, err
			}
		case *login.ClientboundLoginFinished:
			if err := writeTo(cn, &login.ServerboundLoginAcknowledged{}); err != nil {
				return nil, err
			}
			if p.Options&login.OptionCompression != 0 {
				cn.SetCompressionThreshold(threshold)
			}
			c.withLock(func() {
				c.profile = p.GameProfile
				c.inConfig = true
				c.setState(packetid.Configuration)
			})
			return cn, nil
		}
	}
}

func (c *Client) withLock(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fn()
}

// sendBrandAndInformation is send_brand and send_client_information, which
// run once the client leaves the login state.
func (c *Client) sendBrandAndInformation() {
	var w buf.Writer
	w.Text("vanilla")
	c.sendConfig(&config.ServerboundCustomPayload{Identifier: core.MinecraftID("brand"), Data: w.B})
	c.sendConfig(&config.ServerboundClientInformation{Information: c.clientInfo})
}

// authWithAccount is auth_with_account: answer the server's key and, for an
// online-mode server and an account with a token, tell the session server,
// refreshing the token once if it was rejected.
func (c *Client) authWithAccount(ctx context.Context, p *login.ClientboundKey) (crypto.Session, error) {
	keys, err := crypto.NewSession(crypto.SessionParams{
		ProtocolVersion: ProtocolVersion, Salt: p.Salt, Authenticate: p.ShouldAuthenticate,
		ServerName: p.ServerID, ServerKey: p.PublicKey, ClientName: c.account.Username(),
	})
	if err != nil {
		return keys, err
	}
	if !p.ShouldAuthenticate || c.account.AccessToken() == "" {
		return keys, nil
	}
	for attempt := 1; ; attempt++ {
		err := c.account.join(ctx, keys.ServerID)
		if err == nil {
			return keys, nil
		}
		if attempt >= 2 || !errors.Is(err, auth.ErrInvalidSession) && !errors.Is(err, auth.ErrForbiddenOperation) {
			return keys, err
		}
		if rerr := c.account.Refresh(ctx); rerr != nil {
			return keys, fmt.Errorf("couldn't refresh access token: %w", rerr)
		}
	}
}

func (c *Client) readLoop(cn *conn.Conn, session uint64) {
	for {
		raw, err := cn.ReadRaw()
		if err != nil {
			c.pushInbox(inboxItem{err: err, fatal: true, session: session})
			return
		}
		pk, err := conn.DecodePacket(raw)
		if err != nil {
			c.pushInbox(inboxItem{err: err, session: session})
			continue
		}
		c.pushInbox(inboxItem{packet: pk, session: session})
	}
}

func (c *Client) writeLoop(cn *conn.Conn, q *eventQueue[[]byte]) {
	for {
		batch, ok := q.take()
		if !ok {
			cn.Shutdown()
			// The server closes its side once it sees ours closed; this is
			// for one that doesn't.
			time.AfterFunc(2*time.Second, func() { cn.Close() })
			return
		}
		if err := cn.Writer().WriteBatch(batch...); err != nil {
			c.log.Debug("write failed", "err", err)
			cn.Close()
			return
		}
	}
}

// closeConn ends the session: the connection closes after what is queued
// has been written.
func (c *Client) closeConn() {
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	if c.out != nil {
		c.out.close()
		c.out = nil
	} else if c.conn != nil {
		c.conn.Close()
	}
	c.conn = nil
	if c.ended != nil {
		close(c.ended)
		c.ended = nil
	}
}

// ServerStatus is a server's answer to a status ping.
type ServerStatus struct {
	Response *status.ClientboundStatusResponse
	Latency  time.Duration
}

// Ping asks a server for its status (the server list ping), as azalea's
// ping_server does.
func Ping(ctx context.Context, address string) (ServerStatus, error) {
	host, port, err := splitAddress(address)
	if err != nil {
		return ServerStatus{}, err
	}
	if _, _, err := net.SplitHostPort(address); err != nil {
		address = net.JoinHostPort(address, "25565")
	}
	cn, err := conn.Dial(ctx, address)
	if err != nil {
		return ServerStatus{}, err
	}
	defer cn.Close()
	stop := context.AfterFunc(ctx, func() { cn.Close() })
	defer stop()
	if err := writeTo(cn, &handshake.ServerboundIntention{ProtocolVersion: ProtocolVersion, Hostname: host, Port: port, Intention: handshake.IntentionStatus}); err != nil {
		return ServerStatus{}, err
	}
	if err := writeTo(cn, &status.ServerboundStatusRequest{}); err != nil {
		return ServerStatus{}, err
	}
	var out ServerStatus
	var pingSent time.Time
	for {
		pk, err := cn.ReadPacket()
		if err != nil {
			return out, err
		}
		p, err := decodeLenient(status.NewClientbound, packetid.Status, pk.ID, pk.Payload)
		if err != nil {
			return out, err
		}
		switch p := p.(type) {
		case *status.ClientboundStatusResponse:
			out.Response = p
			sent := time.Now()
			if err := writeTo(cn, &status.ServerboundPingRequest{Time: uint64(sent.UnixMilli())}); err != nil {
				return out, nil
			}
			pingSent = sent
		case *status.ClientboundPongResponse:
			out.Latency = time.Since(pingSent)
			return out, nil
		}
	}
}
