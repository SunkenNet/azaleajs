package client

import (
	"context"
	"os"
	"testing"
	"time"

	"azaleajs/internal/auth"
	"azaleajs/internal/core"
)

// TestServerOnlineMode joins a real server in online mode, which exchanges
// keys, asks the session server for the join by the keys' digest and
// encrypts what follows. AZALEAJS_SESSION_SERVER is a stand-in that both
// sides ask, and that knows a join by its serverId alone; Mojang's server
// finds it with -Dminecraft.api.discovery.host.
func TestServerOnlineMode(t *testing.T) {
	addr, sessions := os.Getenv("AZALEAJS_CLIENT_ONLINE_ADDR"), os.Getenv("AZALEAJS_SESSION_SERVER")
	if addr == "" || sessions == "" {
		t.Skip("AZALEAJS_CLIENT_ONLINE_ADDR and AZALEAJS_SESSION_SERVER name no server")
	}
	services := auth.NewClient()
	services.Base.SessionServer, services.Base.MinecraftServices = sessions, sessions
	account := &Account{username: "online_bot", uuid: core.OfflineUUID("online_bot"), accessToken: "token", auth: services}
	spawned, failed := make(chan struct{}, 1), make(chan string, 8)
	c, err := Join(context.Background(), Options{Address: addr, Account: account, Handler: func(_ *Client, e Event) {
		switch e := e.(type) {
		case SpawnEvent:
			spawned <- struct{}{}
		case DisconnectEvent:
			failed <- "disconnected: " + plain(e.Reason)
		case ConnectionFailedEvent:
			failed <- e.Err.Error()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-spawned:
	case why := <-failed:
		t.Fatal(why)
	case <-time.After(60 * time.Second):
		t.Fatal("not in the world after a minute")
	}
	if err := c.WaitTicks(context.Background(), 40); err != nil {
		t.Fatal(err)
	}
}
