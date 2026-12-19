package client

import (
	"regexp"
	"strings"
	"time"

	"azaleajs/internal/chat"
	"azaleajs/internal/core"
	"azaleajs/internal/crypto"
	"azaleajs/internal/protocol/packets/game"
)

// ChatPacket is a chat message the client received: one of
// *game.ClientboundSystemChat, *game.ClientboundPlayerChat and
// *game.ClientboundDisguisedChat.
type ChatPacket struct {
	System    *game.ClientboundSystemChat
	Player    *game.ClientboundPlayerChat
	Disguised *game.ClientboundDisguisedChat
}

// NewChatPacket is a system chat message with the given text, as azalea's
// ChatPacket::new.
func NewChatPacket(message string) ChatPacket {
	return ChatPacket{System: &game.ClientboundSystemChat{Content: chat.Text(message)}}
}

// guessedChatKeys is azalea's GUESSED_DEFAULT_REGISTRIES_FOR_CHAT: the
// vanilla chat types in registry order, by protocol id.
var guessedChatKeys = []string{
	"chat.type.text",
	"chat.type.emote",
	"commands.message.display.incoming",
	"commands.message.display.outgoing",
	"chat.type.announcement",
	"chat.type.team.text",
	"chat.type.team.sent",
}

func chatTranslationKey(bound game.ChatTypeBound) string {
	if bound.ChatType.Direct != nil {
		return bound.ChatType.Direct.Chat.TranslationKey
	}
	if i := int(bound.ChatType.Reference); i < len(guessedChatKeys) {
		return guessedChatKeys[i]
	}
	return "chat.type.text"
}

func chatMessage(bound game.ChatTypeBound, content chat.FormattedText) chat.FormattedText {
	args := []chat.Argument{chat.TextArgument{Text: textOrEmpty(bound.Name)}, chat.TextArgument{Text: textOrEmpty(content)}}
	if bound.TargetName != nil {
		args = append(args, chat.TextArgument{Text: bound.TargetName})
	}
	return chat.TranslatableComponent{Key: chatTranslationKey(bound), Args: args}
}

func textOrEmpty(t chat.FormattedText) chat.FormattedText {
	if t == nil {
		return chat.TextComponent{}
	}
	return t
}

// Message is the whole message, with the sender part for player and
// disguised messages, using the vanilla chat types.
func (p ChatPacket) Message() chat.FormattedText {
	switch {
	case p.System != nil:
		return textOrEmpty(p.System.Content)
	case p.Player != nil:
		return chatMessage(p.Player.ChatType, p.Player.Content())
	case p.Disguised != nil:
		return chatMessage(p.Disguised.ChatType, p.Disguised.Message)
	}
	return chat.TextComponent{}
}

func plain(t chat.FormattedText) string {
	if t == nil {
		return ""
	}
	return chat.Plain(t)
}

var (
	chatAngleRe   = regexp.MustCompile(`^<(?:\[[^\]]+?\] )?(\w{1,16})> (.+)$`)
	chatBracketRe = regexp.MustCompile(`^\[(?:\[[^\]]+?\] )?(\w{1,16})(?: -> me)?\] (.+)$`)
	chatWhisperRe = regexp.MustCompile(`^(\w{1,16}) whispers(?: to you)?: (.+)$`)
	chatFromRe    = regexp.MustCompile(`^From (?:\[[^\]]+\] )(\w{1,16}): (.+)$`)
	whisperToMeRe = regexp.MustCompile(`^(-> me|\w{1,16} whispers: )`)
	whisperFromRe = regexp.MustCompile(`^From (?:\[[^\]]+\] )?\w{1,16}: `)
)

// SplitSenderAndContent is the sender's name, when it can be told, and the
// content. System messages are matched against the formats vanilla and
// common plugins use.
func (p ChatPacket) SplitSenderAndContent() (sender string, hasSender bool, content string) {
	switch {
	case p.System != nil:
		message := plain(p.System.Content)
		if p.System.Overlay {
			return "", false, message
		}
		for _, re := range []*regexp.Regexp{chatAngleRe, chatBracketRe, chatWhisperRe, chatFromRe} {
			if m := re.FindStringSubmatch(message); m != nil {
				return m[1], true, m[2]
			}
		}
		return "", false, message
	case p.Player != nil:
		return plain(p.Player.ChatType.Name), true, p.Player.Body.Content
	case p.Disguised != nil:
		return plain(p.Disguised.ChatType.Name), true, plain(p.Disguised.Message)
	}
	return "", false, ""
}

func (p ChatPacket) Sender() (string, bool) {
	sender, ok, _ := p.SplitSenderAndContent()
	return sender, ok
}

func (p ChatPacket) Content() string {
	_, _, content := p.SplitSenderAndContent()
	return content
}

// IsWhisper reports a private message to this client.
func (p ChatPacket) IsWhisper() bool {
	if p.System != nil {
		message := plain(p.System.Content)
		if p.System.Overlay {
			return false
		}
		return whisperToMeRe.MatchString(message) || whisperFromRe.MatchString(message)
	}
	if t, ok := p.Message().(chat.TranslatableComponent); ok {
		return t.Key == "commands.message.display.incoming"
	}
	return false
}

// Equal compares the packets the way azalea's derived PartialEq does, by
// their encoded form.
func (p ChatPacket) Equal(o ChatPacket) bool {
	switch {
	case p.System != nil && o.System != nil:
		return string(game.Encode(p.System)) == string(game.Encode(o.System))
	case p.Player != nil && o.Player != nil:
		return string(game.Encode(p.Player)) == string(game.Encode(o.Player))
	case p.Disguised != nil && o.Disguised != nil:
		return string(game.Encode(p.Disguised)) == string(game.Encode(o.Disguised))
	}
	return false
}

func (p ChatPacket) String() string { return plain(p.Message()) }

// filterChatContent is what the vanilla client lets through: no control
// characters or section signs, at most 256 characters.
func filterChatContent(content string) string {
	var b strings.Builder
	n := 0
	for _, r := range content {
		if n == 256 {
			break
		}
		if r <= 0x1f || r == 0x7f || r == '§' {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// chatSigningSession is azalea's ChatSigningSession.
type chatSigningSession struct {
	sessionID    core.UUID
	messagesSent uint32
}

func (c *Client) chatPacket(content string) game.ServerboundPacket {
	now := time.Now()
	salt := crypto.MakeSalt()
	var signature *crypto.MessageSignature
	if c.signing != nil {
		if certs := c.account.Certs(); certs != nil {
			sig, err := crypto.SignChatMessage(crypto.SignChatMessageOptions{
				AccountUUID:     c.account.UUID(),
				ChatSessionUUID: c.signing.sessionID,
				MessageIndex:    c.signing.messagesSent,
				Salt:            salt,
				Timestamp:       now,
				Message:         content,
				PrivateKey:      certs.PrivateKey,
			})
			if err == nil {
				signature = &sig
				c.signing.messagesSent++
			}
		}
	}
	return &game.ServerboundChat{
		Message:          content,
		Timestamp:        uint64(now.UnixMilli()),
		Salt:             salt,
		Signature:        signature,
		LastSeenMessages: game.LastSeenMessagesUpdate{Acknowledged: core.NewFixedBitSet(20)},
	}
}

// sendChatKind is azalea's handle_send_chat_kind_event.
func (c *Client) sendChatKind(content string, command bool) {
	content = filterChatContent(content)
	if command {
		c.sendGame(&game.ServerboundChatCommand{Command: content})
		return
	}
	c.sendGame(c.chatPacket(content))
}
