// Runs examples/echo-bot.js and checks it with a second player: what the friend says comes back, and "come" brings
// the echo bot over. Prints "echo bot: ok" and exits 0.
import '../../examples/echo-bot.js';
import { Client, XZRadiusGoal } from 'azaleajs:client';

const echoName = process.env.MC_USERNAME || 'echo_bot';
const friend = Client.join({ username: 'friend_bot', address: process.env.MC_HOST + ':' + process.env.MC_PORT });

function fail(reason) {
  console.log('echo bot: FAIL ' + reason);
  process.exit(1);
}

// Resolves true when the echo bot says exactly `text` within `millis`.
function heard(text, millis) {
  return new Promise((resolve) => {
    const timer = setTimeout(() => {
      friend.off('chat', listener);
      resolve(false);
    }, millis);
    const listener = (packet) => {
      if (packet.sender === echoName && packet.content === text) {
        clearTimeout(timer);
        friend.off('chat', listener);
        resolve(true);
      }
    };
    friend.on('chat', listener);
  });
}

friend.once('spawn', async () => {
  await friend.waitTicks(60);
  const echoed = heard('ping-123', 8000);
  friend.chat('ping-123');
  if (!(await echoed)) {
    fail('the echo bot did not repeat what the friend said');
  }
  console.log('echo bot: echo works');
  const start = friend.position();
  await friend.goto(new XZRadiusGoal(start.x + 10, start.z + 6, 1)).catch(() => undefined);
  const coming = heard('coming', 8000);
  friend.chat('come');
  if (!(await coming)) {
    fail('the echo bot did not answer "come"');
  }
  for (let second = 0; second < 30; second++) {
    await friend.waitTicks(20);
    const echo = friend.nearestEntity((entity) => entity.username === echoName, 64);
    if (echo && echo.position.distanceTo(friend.position()) <= 3.5) {
      console.log('echo bot: the echo bot came to the friend');
      console.log('echo bot: ok');
      process.exit(0);
    }
  }
  fail('the echo bot did not come within 30 s');
});
