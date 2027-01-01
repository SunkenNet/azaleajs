package bedrock

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What keeps a session alive: the answers a server waits for, death and
// respawn, changes of dimension, and how a session ends.
type life struct {
	dead       bool
	deaths     int
	cause      string
	deathText  []string
	respawning bool
	spawnState byte
	latency    int
	changing   *dimensionChange
	transfer   *transferTarget
	ended      object
	credits    bool
}

// A client acknowledges a change of dimension once it has seen the new place.
// Servers may wait for that before they send the place, so it also goes out
// after the server's own acknowledgement or a short wait.
type dimensionChange struct {
	since  uint64
	screen protocol.Optional[uint32]
	acked  bool
}

const (
	dimensionAckTicks  = 20
	dimensionLoadTicks = 200
)

type transferTarget struct {
	Address string `json:"address"`
	Port    uint16 `json:"port"`
	Reload  bool   `json:"reload_world"`
	Title   string `json:"title,omitempty"`
	Body    string `json:"body,omitempty"`
	// Followed tells whether this client joins the other server: like every
	// server it joins, that one has to be on this machine.
	Followed bool `json:"followed"`
}

func (t transferTarget) address() string {
	return net.JoinHostPort(t.Address, strconv.Itoa(int(t.Port)))
}

var errTransfer = errors.New("transferred to another server")

func loopbackHost(host string) (string, bool) {
	if strings.EqualFold(host, "localhost") {
		return "127.0.0.1", true
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil || !ip.IsLoopback() || ip.Is4In6() || ip.Zone() != "" {
		return host, false
	}
	return ip.String(), true
}

func reasonName(code int32) string {
	if code >= 0 && int(code) < len(disconnectReasons) && disconnectReasons[code] != "" {
		return disconnectReasons[code]
	}
	return fmt.Sprintf("reason_%d", code)
}

func disconnectState(p *packet.Disconnect) object {
	return object{"reason": reasonName(p.Reason), "code": p.Reason, "message": clip(p.Message, 4096),
		"filtered_message": clip(p.FilteredMessage, 4096), "screen_hidden": p.HideDisconnectionScreen}
}

// end describes how the session ended, for the log and for the last state.
func (s *session) end(err error) error {
	var d *packet.Disconnect
	if d = s.tap.reason(); d == nil {
		if s.life.ended == nil {
			s.life.ended = object{"reason": "connection_lost", "code": -1, "message": err.Error()}
		}
		return err
	}
	s.life.ended = disconnectState(d)
	message := d.Message
	if d.HideDisconnectionScreen {
		message = "(no screen)"
	}
	return fmt.Errorf("disconnected by the server: %s (%d): %s", reasonName(d.Reason), d.Reason, clip(message, 1024))
}

func (s *session) receiveSession(pk packet.Packet) (bool, error) {
	switch p := pk.(type) {
	case *packet.NetworkStackLatency:
		if p.NeedsResponse {
			s.life.latency++
			return true, s.send(&packet.NetworkStackLatency{Timestamp: p.Timestamp})
		}
	case *packet.PlayStatus:
		s.note("PlayStatus", object{"status": p.Status})
	case *packet.Disconnect:
		s.life.ended = disconnectState(p)
	case *packet.ChangeDimension:
		return true, s.changeDimension(p)
	case *packet.PlayerAction:
		if p.ActionType == protocol.PlayerActionDimensionChangeDone {
			return true, s.acknowledgeDimension()
		}
		s.note("PlayerAction", object{"action": p.ActionType, "position": p.BlockPosition, "face": p.BlockFace})
	case *packet.Respawn:
		return true, s.respawned(p)
	case *packet.DeathInfo:
		s.life.cause = clip(p.Cause, 512)
		s.life.deathText = clipAll(p.Messages, 16, 1024)
		s.die()
	case *packet.SetHealth:
		s.setHealth(float32(p.Health))
	case *packet.ShowCredits:
		s.life.credits = p.StatusType == packet.ShowCreditsStatusStart
		if s.life.credits {
			// A player who closes the credits tells the server, which then goes on.
			s.life.credits = false
			s.note("ShowCredits", object{"closed": true})
			return true, s.send(&packet.ShowCredits{PlayerRuntimeID: s.data.EntityRuntimeID, StatusType: packet.ShowCreditsStatusEnd})
		}
	case *packet.Transfer:
		return true, s.transferTo(p)
	case *packet.ServerStats:
		s.note("ServerStats", object{"server_time": p.ServerTime, "network_time": p.NetworkTime})
	case *packet.SimulationType:
		s.note("SimulationType", object{"type": p.SimulationType})
	case *packet.ShowProfile:
		s.note("ShowProfile", object{"xuid": clip(p.XUID, 64)})
	case *packet.ShowStoreOffer:
		s.note("ShowStoreOffer", object{"offer": p.OfferID.String(), "type": p.Type})
	case *packet.AwardAchievement:
		s.note("AwardAchievement", object{"id": p.AchievementID})
	case *packet.ServerStoreInfo:
		info, set := p.StoreInfo.Value()
		s.note("ServerStoreInfo", object{"set": set, "info": info})
	case *packet.ServerPresenceInfo:
		info, set := p.PresenceInfo.Value()
		s.note("ServerPresenceInfo", object{"set": set, "info": info})
	case *packet.ClientboundMatchmakingState:
		options, set := p.Options.Value()
		s.note("ClientboundMatchmakingState", object{"state": p.State, "destination": clip(p.DestinationName, 256), "has_options": set, "options": options})
	case *packet.ScriptCustomEvent:
		s.note("ScriptCustomEvent", object{"name": clip(p.EventName, 256), "data": clip(string(p.EventData), 4096)})
	case *packet.ScriptMessage:
		s.note("ScriptMessage", object{"name": clip(p.Identifier, 256), "data": clip(string(p.Data), 4096)})
	case *packet.PlayerVideoCapture:
		s.note("PlayerVideoCapture", object{"action": p.Action, "fps": p.FrameRate, "prefix": clip(p.FilePrefix, 256)})
	case *packet.FilterText:
		s.note("FilterText", object{"text": clip(p.Text, 4096), "from_server": p.FromServer})
	default:
		return false, nil
	}
	return true, nil
}

func clipAll(list []string, count, size int) []string {
	out := make([]string, 0, min(len(list), count))
	for _, text := range list[:min(len(list), count)] {
		out = append(out, clip(text, size))
	}
	return out
}

func (s *session) changeDimension(p *packet.ChangeDimension) error {
	log.Printf("dimension %d at %v", p.Dimension, p.Position)
	s.data.Dimension = p.Dimension
	s.pos, s.velocity = finiteVec(p.Position), vec{}
	s.clearWorld()
	s.life.changing = &dimensionChange{since: s.tick, screen: p.LoadingScreenID}
	return s.send(&packet.ServerBoundLoadingScreen{Type: packet.LoadingScreenTypeStart, LoadingScreenID: p.LoadingScreenID})
}

func (s *session) acknowledgeDimension() error {
	c := s.life.changing
	if c == nil || c.acked {
		return nil
	}
	c.acked = true
	return s.send(&packet.PlayerAction{EntityRuntimeID: s.data.EntityRuntimeID, ActionType: protocol.PlayerActionDimensionChangeDone})
}

// stepLife ends a loading screen once the new place is there.
func (s *session) stepLife() error {
	c := s.life.changing
	if c == nil {
		return nil
	}
	waited := s.tick - c.since
	if loaded := s.loaded(); loaded || waited >= dimensionAckTicks {
		if err := s.acknowledgeDimension(); err != nil {
			return err
		}
		if loaded || waited >= dimensionLoadTicks {
			s.life.changing = nil
			return s.send(&packet.ServerBoundLoadingScreen{Type: packet.LoadingScreenTypeEnd, LoadingScreenID: c.screen})
		}
	}
	return nil
}

func (s *session) setHealth(health float32) {
	s.health = health
	if health <= 0 {
		s.die()
	} else if s.life.dead && !s.life.respawning {
		s.life.dead = false
	}
}

func (s *session) die() {
	if s.life.dead {
		return
	}
	s.life.dead, s.life.respawning = true, false
	s.life.deaths++
	log.Printf("died: %s", printable(s.life.cause))
}

// respawn presses the button of the death screen.
func (s *session) respawn() error {
	if !s.life.dead {
		return fmt.Errorf("the player is not dead")
	}
	s.life.respawning = true
	return s.send(&packet.Respawn{Position: s.pos, State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: s.data.EntityRuntimeID})
}

func (s *session) respawned(p *packet.Respawn) error {
	s.life.spawnState = p.State
	switch p.State {
	case packet.RespawnStateSearchingForSpawn:
		if s.ruleOn("doimmediaterespawn") && s.life.dead {
			return s.respawn()
		}
	case packet.RespawnStateReadyToSpawn:
		if !s.life.respawning {
			return nil
		}
		s.life.respawning, s.life.dead = false, false
		s.life.cause, s.life.deathText = "", nil
		s.pos, s.velocity = finiteVec(p.Position), vec{}
		s.teleport = true
		return s.send(&packet.PlayerAction{EntityRuntimeID: s.data.EntityRuntimeID, ActionType: protocol.PlayerActionRespawn, BlockFace: -1})
	}
	return nil
}

func (s *session) transferTo(p *packet.Transfer) error {
	t := &transferTarget{Address: clip(p.Address, 253), Port: p.Port, Reload: p.ReloadWorld}
	if ui, ok := p.UIOptions.Value(); ok {
		title, _ := ui.TitleText.Value()
		body, _ := ui.BodyText.Value()
		t.Title, t.Body = clip(title, 1024), clip(body, 1024)
	}
	s.life.transfer = t
	host, local := loopbackHost(t.Address)
	if !local || t.Port == 0 {
		s.life.ended = object{"reason": "transfer", "code": -1, "message": "to " + t.address()}
		return fmt.Errorf("transferred to %s, which this client does not follow: it only joins servers on this machine", t.address())
	}
	t.Address, t.Followed = host, true
	return errTransfer
}

func (s *session) lifeState() object {
	l := &s.life
	out := object{"dead": l.dead, "deaths": l.deaths, "respawning": l.respawning, "latency_answers": l.latency, "changing_dimension": l.changing != nil}
	if l.dead {
		out["cause"], out["messages"] = l.cause, l.deathText
	}
	if l.transfer != nil {
		out["transfer"] = l.transfer
	}
	return out
}
