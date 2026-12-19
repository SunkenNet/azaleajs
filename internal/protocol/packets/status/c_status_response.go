package status

import (
	"math"
	"reflect"

	"azaleajs/internal/buf"
	"azaleajs/internal/chat"
	"azaleajs/internal/nbt/jsonvalue"
	"azaleajs/internal/protocol/packetid"
)

type Version struct {
	Name     string
	Protocol int32
}

type SamplePlayer struct {
	ID   string
	Name string
}

type Players struct {
	Max    int32
	Online int32
	Sample []SamplePlayer
}

type ClientboundStatusResponse struct {
	Description        chat.FormattedText
	Favicon            *string
	Players            *Players
	Version            *Version
	EnforcesSecureChat *bool
	Contact            *string
}

func (*ClientboundStatusResponse) ID() int32 { return packetid.StatusClientboundStatusResponse }

func (*ClientboundStatusResponse) clientboundPacket() {}

// Read parses the JSON the packet carries. Like azalea's lenient codec, a
// field that is missing or malformed takes its default.
func (p *ClientboundStatusResponse) Read(r *buf.Reader) {
	text := r.Text()
	if r.Err() != nil {
		return
	}
	v, err := jsonvalue.Unmarshal([]byte(text))
	if err != nil {
		r.Fail(err)
		return
	}
	o, ok := v.(*jsonvalue.Object)
	if !ok {
		r.Failf("expected a JSON object in the status response, got %T", v)
		return
	}
	*p = ClientboundStatusResponse{Description: chat.TextComponent{}}
	if v, ok := o.Get("description"); ok {
		if t, err := chat.FromJSON(v); err == nil {
			p.Description = t
		}
	}
	p.Favicon = jsonField(o, "favicon", jsonAs[string])
	p.Players = jsonField(o, "players", jsonPlayers)
	p.Version = jsonField(o, "version", jsonVersion)
	p.EnforcesSecureChat = jsonField(o, "enforcesSecureChat", jsonAs[bool])
	p.Contact = jsonField(o, "contact", jsonAs[string])
}

// Write writes the fields in azalea's order, leaving out those at their
// default, as compact JSON.
func (p *ClientboundStatusResponse) Write(w *buf.Writer) {
	o := jsonvalue.NewObject()
	if p.Description != nil && !reflect.DeepEqual(p.Description, chat.TextComponent{}) {
		o.Set("description", chat.ToJSON(p.Description))
	}
	if p.Favicon != nil {
		o.Set("favicon", *p.Favicon)
	}
	if p.Players != nil {
		players := jsonvalue.NewObject()
		players.Set("max", int64(p.Players.Max))
		players.Set("online", int64(p.Players.Online))
		if len(p.Players.Sample) > 0 {
			sample := make([]any, len(p.Players.Sample))
			for i, s := range p.Players.Sample {
				player := jsonvalue.NewObject()
				player.Set("id", s.ID)
				player.Set("name", s.Name)
				sample[i] = player
			}
			players.Set("sample", sample)
		}
		o.Set("players", players)
	}
	if p.Version != nil {
		version := jsonvalue.NewObject()
		version.Set("name", p.Version.Name)
		version.Set("protocol", int64(p.Version.Protocol))
		o.Set("version", version)
	}
	if p.EnforcesSecureChat != nil {
		o.Set("enforcesSecureChat", *p.EnforcesSecureChat)
	}
	if p.Contact != nil {
		o.Set("contact", *p.Contact)
	}
	text, err := jsonvalue.Marshal(o)
	if err != nil {
		w.Fail(err)
		return
	}
	w.Text(string(text))
}

func jsonField[T any](o *jsonvalue.Object, key string, decode func(any) (T, bool)) *T {
	v, ok := o.Get(key)
	if !ok {
		return nil
	}
	t, ok := decode(v)
	if !ok {
		return nil
	}
	return &t
}

func jsonAs[T any](v any) (T, bool) {
	t, ok := v.(T)
	return t, ok
}

func jsonInt32(v any) (int32, bool) {
	switch n := v.(type) {
	case int64:
		if n >= math.MinInt32 && n <= math.MaxInt32 {
			return int32(n), true
		}
	case uint64:
		if n <= math.MaxInt32 {
			return int32(n), true
		}
	}
	return 0, false
}

func jsonVersion(v any) (Version, bool) {
	o, ok := v.(*jsonvalue.Object)
	if !ok {
		return Version{}, false
	}
	name := jsonField(o, "name", jsonAs[string])
	protocol := jsonField(o, "protocol", jsonInt32)
	if name == nil || protocol == nil {
		return Version{}, false
	}
	return Version{Name: *name, Protocol: *protocol}, true
}

func jsonPlayers(v any) (Players, bool) {
	o, ok := v.(*jsonvalue.Object)
	if !ok {
		return Players{}, false
	}
	maxPlayers := jsonField(o, "max", jsonInt32)
	online := jsonField(o, "online", jsonInt32)
	if maxPlayers == nil || online == nil {
		return Players{}, false
	}
	players := Players{Max: *maxPlayers, Online: *online}
	if sample, ok := o.Get("sample"); ok {
		if list, ok := sample.([]any); ok {
			for _, item := range list {
				player, ok := jsonSamplePlayer(item)
				if !ok {
					players.Sample = nil
					break
				}
				players.Sample = append(players.Sample, player)
			}
		}
	}
	return players, true
}

func jsonSamplePlayer(v any) (SamplePlayer, bool) {
	o, ok := v.(*jsonvalue.Object)
	if !ok {
		return SamplePlayer{}, false
	}
	id := jsonField(o, "id", jsonAs[string])
	name := jsonField(o, "name", jsonAs[string])
	if id == nil || name == nil {
		return SamplePlayer{}, false
	}
	return SamplePlayer{ID: *id, Name: *name}, true
}
