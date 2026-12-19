// Package client is a port of azalea-client and the non-pathfinder parts of
// the azalea crate: a Minecraft Java Edition bot that joins a server, keeps
// a view of the world and its entities, moves with the physics package and
// mines, attacks, uses items, chats and clicks inventories.
//
// azalea runs every bot as an entity in one bevy ECS. Here each bot is a
// Client. A reader goroutine per connection frames packets into the
// client's inbox; the client's loop goroutine then, holding the client's
// lock, handles the queued packets in arrival order, runs azalea's Update
// systems (including the actions queued through the API since the last
// frame) and, on a 50 ms game tick, the GameTick systems in azalea's
// schedule order. Events go out after the lock is released, in the order
// they happened. A Swarm runs many clients that share one world.Worlds and
// entity.Store per server address and one 20 TPS ticker.
package client
