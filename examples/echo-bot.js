// An echo bot on azalea's client: it repeats what other players say, and follows whoever says "come" until someone
// says "stop". Run it with `azaleajs run examples/echo-bot.js --server host:port`.
import { Client, RadiusGoal } from 'azaleajs:client';

const client = Client.join({
  username: process.env.MC_USERNAME || 'echo_bot',
  address: (process.env.MC_HOST || 'localhost') + ':' + (process.env.MC_PORT || 25565),
});

let following = null;

// Walks toward the player every second while it is following them.
function follow(username) {
  following = username;
  const step = () => {
    if (following !== username || !client.isAlive()) {
      return;
    }
    const player = client.nearestEntity((entity) => entity.username === username, 128);
    if (player && player.position.distanceTo(client.position()) > 2) {
      client.startGoto(new RadiusGoal(player.position, 2));
    }
    setTimeout(step, 1000);
  };
  step();
}

client.on('spawn', () => client.chat('echo bot ready'));

client.on('chat', (packet) => {
  // Only what another player said (azalea's ChatPacket splits the sender from the content).
  if (!packet.sender || packet.sender === client.username() || packet.whisper) {
    return;
  }
  if (packet.content === 'come') {
    if (!client.nearestEntity((entity) => entity.username === packet.sender, 128)) {
      client.chat("I can't see you");
      return;
    }
    client.chat('coming');
    follow(packet.sender);
    return;
  }
  if (packet.content === 'stop') {
    following = null;
    client.stopPathfinding();
    client.chat('stopped');
    return;
  }
  client.chat(packet.content);
});

client.on('disconnect', ({ reason }) => console.log('disconnected:', reason));
client.on('error', (error) => console.log('error:', error.message));
