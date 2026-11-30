// Dialogs and the HUD against a real server. The e2e script shows this bot a vanilla dialog from the console
// (/dialog show), shows it again and clears it (/dialog clear), and sets a title. The bot reads the dialog (title,
// body, input, buttons), fills the input and clicks: the button's dynamic/run_command sends `/msg dialog_bot <name>`
// as the player, which the server echoes back. Prints "dialog bot: ok" and exits 0 when all of that worked.
import { Client } from 'azaleajs:client';
import { Dialogs } from 'azaleajs:dialogs';
import { Hud } from 'azaleajs:hud';

const client = Client.join({ username: 'dialog_bot' });
const hud = new Hud();
const dialogs = new Dialogs(hud);
hud.attach(client);
dialogs.attach(client);

function fail(reason) {
  console.log('dialog bot: FAIL ' + reason);
  process.exit(1);
}

async function until(test, seconds, what) {
  for (let tick = 0; tick < seconds * 20; tick++) {
    if (test()) {
      return;
    }
    await client.waitTicks(1);
  }
  fail('timed out waiting for ' + what);
}

client.once('spawn', async () => {
  let echoed = false;
  client.on('chat', (packet) => {
    if (packet.message.includes('picked-north')) {
      echoed = true;
    }
  });
  console.log('dialog bot: ready');

  await until(() => dialogs.view() !== null, 40, 'the first dialog');
  const view = dialogs.view();
  console.log('dialog bot: view ' + JSON.stringify(view));
  if (view.title !== 'Pick a side') fail('title ' + view.title);
  if (view.body.length !== 1 || !String(view.body[0]).includes('Where to')) fail('body ' + JSON.stringify(view.body));
  if (view.inputs.length !== 1 || view.inputs[0].key !== 'side') fail('inputs ' + JSON.stringify(view.inputs));
  if (view.buttons.length < 1 || view.buttons[0].label !== 'Go') fail('buttons ' + JSON.stringify(view.buttons));
  const did = dialogs.click(client, 'Go', { side: 'picked-north' });
  console.log('dialog bot: clicked: ' + did);
  await until(() => echoed, 10, 'the command the button ran');

  await until(() => dialogs.opened >= 2 && dialogs.view() !== null, 40, 'the second dialog');
  await until(() => dialogs.view() === null, 40, '/dialog clear');
  await until(() => JSON.stringify(hud.title ?? '').includes('Dialog done'), 40, 'the title');
  console.log('dialog bot: ok');
  process.exit(0);
});
