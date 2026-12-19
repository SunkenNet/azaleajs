package client

import (
	"testing"
)

func receiveSwarmChat(s *swarmChat, c *Client, message string) []ChatPacket {
	p := NewChatPacket(message)
	if s.receive(c, p) {
		return []ChatPacket{p}
	}
	return nil
}

func equalChats(a, b []ChatPacket) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

func TestSwarmChat(t *testing.T) {
	s := newSwarmChat()
	bot0, bot1 := &Client{}, &Client{}

	if got := receiveSwarmChat(&s, bot0, "a"); !equalChats(got, []ChatPacket{NewChatPacket("a")}) {
		t.Fatalf("first a: %v", got)
	}
	if s.index[bot0] != 1 {
		t.Fatalf("bot0 index %d", s.index[bot0])
	}
	if got := receiveSwarmChat(&s, bot1, "a"); got != nil {
		t.Fatalf("second bot's a: %v", got)
	}
	if s.index[bot1] != 1 {
		t.Fatalf("bot1 index %d", s.index[bot1])
	}
	if got := receiveSwarmChat(&s, bot0, "a"); !equalChats(got, []ChatPacket{NewChatPacket("a")}) {
		t.Fatalf("bot0's second a: %v", got)
	}
	if got := receiveSwarmChat(&s, bot1, "b"); !equalChats(got, []ChatPacket{NewChatPacket("b")}) {
		t.Fatalf("b: %v", got)
	}
}

func TestSwarmChatNewBot(t *testing.T) {
	s := newSwarmChat()
	bot0 := &Client{}
	if got := receiveSwarmChat(&s, bot0, "a"); !equalChats(got, []ChatPacket{NewChatPacket("a")}) {
		t.Fatalf("a: %v", got)
	}
	bot1 := &Client{}
	if got := receiveSwarmChat(&s, bot1, "b"); !equalChats(got, []ChatPacket{NewChatPacket("b")}) {
		t.Fatalf("b: %v", got)
	}
}
