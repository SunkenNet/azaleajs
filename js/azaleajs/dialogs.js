// The dialog a player has open, as plain text, and clicking it, for the mc_dialog tools. A dialog (a server's own
// dialog, /dialog show on vanilla) is drawn by the client from one show_dialog packet: a title, body lines,
// inputs and buttons, each button with the action the client runs when it is pressed.
//
// A click does what the vanilla client does. run_command sends the command as the player; dynamic/run_command fills the
// $(key) places of its template from the inputs; custom and dynamic/custom send custom_click_action with the action's
// id and a payload: the inputs by key (text and option as strings, a toggle as a byte, a range as a float) with the
// action's additions on top, which is how a server's dialog can tell which session and node was clicked. show_dialog
// opens the dialog it carries; open_url, copy_to_clipboard, suggest_command and change_page touch only the client and
// are reported, not played. after_action decides whether the dialog stays (none, wait_for_response) or closes (close,
// the default).
//
// The engine hands show_dialog over as JSON (made tagged again with azaleajs:nbt so the logic below reads NBT), and
// writes custom_click_action itself.
import nbt from 'azaleajs:nbt';

const NAMESPACE = 'minecraft:';
const AFTER_CLOSE = 'close';
const DEFAULT_TRUE = 'true';
const DEFAULT_FALSE = 'false';
const CLIENT_ONLY = ['open_url', 'copy_to_clipboard', 'suggest_command', 'change_page'];
const TEMPLATE_PLACE = /\$\(([A-Za-z0-9_]+)\)/g;
function shortType(type) {
  const text = String(type ?? '');
  if (text.startsWith(NAMESPACE)) {
    return text.slice(NAMESPACE.length);
  }
  return text;
}

// The compound's entry as a plain value, or the fallback when it has none.
function plain(compound, name, fallback) {
  const tag = compound[name];
  if (tag === undefined) {
    return fallback;
  }
  return nbt.simplify(tag);
}

// A list tag's compounds (each still tagged), or the one compound where the server sent a single entry.
function compounds(tag) {
  if (tag === undefined) {
    return [];
  }
  if (tag.type === 'compound') {
    return [tag.value];
  }
  if (tag.type !== 'list' || tag.value.type !== 'compound') {
    return [];
  }
  return tag.value.value;
}

export class Dialogs {

  constructor(hud) {
    this.hud = hud;
    this.client = null;
    this.open = null;
    this.opened = 0;
    this.listeners = [];
  }

  // Called as soon as the client exists, like the HUD: a server may show a dialog while the player is still joining.
  attach(client) {
    this.client = client;
    client.on('showDialog', data => {
      if (data.data) {
        this.onShow({ dialog: { data: nbt.toTagged(data.data) } });
      } else {
        this.onShow({ dialog: { id: data.registry ?? null } });
      }
    });
    client.on('clearDialog', () => this.onClear());
  }

  onShow(packet) {
    const data = packet.dialog?.data;
    if (!data || data.type !== 'compound') {
      this.open = { registry: packet.dialog?.id ?? null, root: null, values: new Map() };
    } else {
      this.open = this.openOf(data.value);
    }
    this.opened++;
    for (const listener of this.listeners) {
      listener(this.view());
    }
  }

  onClear() {
    this.open = null;
  }

  // Calls back with the dialog's view each time the server shows one; returns the function that stops it.
  onOpen(listener) {
    this.listeners.push(listener);
    return () => {
      this.listeners = this.listeners.filter(kept => kept !== listener);
    };
  }

  openOf(root) {
    const values = new Map();
    for (const input of compounds(root.inputs)) {
      const key = plain(input, 'key', '');
      values.set(key, this.initialValue(input));
    }
    return { registry: null, root, values };
  }

  initialValue(input) {
    const type = shortType(plain(input, 'type', ''));
    if (type === 'boolean') {
      return plain(input, 'initial', 0) === 1;
    }
    if (type === 'number_range') {
      const start = plain(input, 'start', 0);
      const end = plain(input, 'end', 0);
      return plain(input, 'initial', (start + end) / 2);
    }
    if (type === 'single_option') {
      const options = compounds(input.options);
      for (const option of options) {
        if (plain(option, 'initial', 0) === 1) {
          return plain(option, 'id', '');
        }
      }
      if (options.length > 0) {
        return plain(options[0], 'id', '');
      }
      return '';
    }
    return plain(input, 'initial', '');
  }

  // Every button of the open dialog in the order the client lays them out: the dialog's own, then its exit button.
  buttons() {
    const root = this.open.root;
    const type = shortType(plain(root, 'type', ''));
    const found = [];
    if (type === 'notice') {
      found.push({ tag: root.action?.value ?? {}, exit: true, fallback: 'OK' });
    } else if (type === 'confirmation') {
      found.push({ tag: root.yes?.value ?? {}, exit: false, fallback: 'Yes' });
      found.push({ tag: root.no?.value ?? {}, exit: true, fallback: 'No' });
    } else {
      for (const action of compounds(root.actions)) {
        found.push({ tag: action, exit: false, fallback: '' });
      }
      if (root.exit_action !== undefined) {
        found.push({ tag: root.exit_action.value, exit: true, fallback: 'Back' });
      }
    }
    return found;
  }

  actionSummary(tag) {
    const action = tag.action?.value;
    if (action === undefined) {
      return 'none';
    }
    const type = shortType(plain(action, 'type', ''));
    if (type === 'run_command') {
      return 'run_command ' + plain(action, 'command', '');
    }
    if (type === 'dynamic/run_command') {
      return 'dynamic/run_command ' + plain(action, 'template', '');
    }
    if (type === 'custom' || type === 'dynamic/custom') {
      return type + ' ' + plain(action, 'id', '');
    }
    return type;
  }

  inputView(input) {
    const type = shortType(plain(input, 'type', ''));
    const key = plain(input, 'key', '');
    const view = { key, type, label: this.hud.text(input.label), value: this.open.values.get(key) };
    if (type === 'text') {
      view.maxLength = plain(input, 'max_length', 32);
    }
    if (type === 'number_range') {
      view.start = plain(input, 'start', 0);
      view.end = plain(input, 'end', 0);
      const step = plain(input, 'step', null);
      if (step !== null) {
        view.step = step;
      }
    }
    if (type === 'single_option') {
      view.options = [];
      for (const option of compounds(input.options)) {
        const id = plain(option, 'id', '');
        let display = id;
        if (option.display !== undefined) {
          display = this.hud.text(option.display);
        }
        view.options.push({ id, display });
      }
    }
    return view;
  }

  bodyLine(body) {
    const type = shortType(plain(body, 'type', ''));
    if (type === 'item') {
      const item = plain(body, 'item', {});
      let line = '[item] ' + (item.id ?? '?') + ' x' + (item.count ?? 1);
      const description = body.description?.value;
      if (description !== undefined) {
        line += ': ' + this.hud.text(description.contents ?? body.description);
      }
      return line;
    }
    return this.hud.text(body.contents);
  }

  // The open dialog as text, or null when none is open.
  view() {
    if (this.open === null) {
      return null;
    }
    if (this.open.root === null) {
      return { registry: this.open.registry, note: 'a dialog from the server\'s registry; its contents are not sent' };
    }
    const root = this.open.root;
    const view = {
      type: shortType(plain(root, 'type', '')),
      title: this.hud.text(root.title),
      body: [],
      inputs: [],
      buttons: [],
      closesWithEscape: plain(root, 'can_close_with_escape', 1) === 1,
      afterAction: plain(root, 'after_action', AFTER_CLOSE),
    };
    for (const body of compounds(root.body)) {
      view.body.push(this.bodyLine(body));
    }
    for (const input of compounds(root.inputs)) {
      view.inputs.push(this.inputView(input));
    }
    const buttons = this.buttons();
    for (let index = 0; index < buttons.length; index++) {
      const button = buttons[index];
      let label = button.fallback;
      if (button.tag.label !== undefined) {
        label = this.hud.text(button.tag.label);
      }
      const entry = { button: index, label, action: this.actionSummary(button.tag) };
      if (button.tag.tooltip !== undefined) {
        entry.tooltip = this.hud.text(button.tag.tooltip);
      }
      if (button.exit) {
        entry.exit = true;
      }
      view.buttons.push(entry);
    }
    return view;
  }

  // Sets inputs by key before a click, checked as the client's widgets would bound them.
  fill(values) {
    for (const input of compounds(this.open.root.inputs)) {
      const key = plain(input, 'key', '');
      if (values[key] === undefined) {
        continue;
      }
      this.open.values.set(key, this.checked(input, key, values[key]));
    }
    for (const key of Object.keys(values)) {
      if (!this.open.values.has(key)) {
        throw new Error('the dialog has no input ' + key + '; mc_dialog lists them');
      }
    }
  }

  checked(input, key, value) {
    const type = shortType(plain(input, 'type', ''));
    if (type === 'boolean') {
      return value === true || value === 'true';
    }
    if (type === 'number_range') {
      const number = Number(value);
      const start = plain(input, 'start', 0);
      const end = plain(input, 'end', 0);
      if (Number.isNaN(number) || number < Math.min(start, end) || number > Math.max(start, end)) {
        throw new Error(key + ' takes a number from ' + start + ' to ' + end);
      }
      return number;
    }
    if (type === 'single_option') {
      for (const option of compounds(input.options)) {
        if (plain(option, 'id', '') === String(value)) {
          return String(value);
        }
      }
      throw new Error(key + ' has no option ' + value);
    }
    const text = String(value);
    const longest = plain(input, 'max_length', 32);
    if (text.length > longest) {
      throw new Error(key + ' takes at most ' + longest + ' characters');
    }
    return text;
  }

  // An input's value as a command template takes it.
  templateText(input, value) {
    const type = shortType(plain(input, 'type', ''));
    if (type === 'boolean') {
      if (value) {
        return plain(input, 'on_true', DEFAULT_TRUE);
      }
      return plain(input, 'on_false', DEFAULT_FALSE);
    }
    return String(value);
  }

  // An input's value as the click payload carries it.
  payloadTag(input, value) {
    const type = shortType(plain(input, 'type', ''));
    if (type === 'boolean') {
      if (value) {
        return nbt.byte(1);
      }
      return nbt.byte(0);
    }
    if (type === 'number_range') {
      return nbt.float(value);
    }
    return nbt.string(String(value));
  }

  filledTemplate(template) {
    const texts = new Map();
    for (const input of compounds(this.open.root.inputs)) {
      const key = plain(input, 'key', '');
      texts.set(key, this.templateText(input, this.open.values.get(key)));
    }
    return template.replace(TEMPLATE_PLACE, (place, key) => texts.get(key) ?? place);
  }

  dynamicPayload(action) {
    const payload = {};
    for (const input of compounds(this.open.root.inputs)) {
      const key = plain(input, 'key', '');
      payload[key] = this.payloadTag(input, this.open.values.get(key));
    }
    const additions = action.additions?.value ?? {};
    for (const name of Object.keys(additions)) {
      payload[name] = additions[name];
    }
    return nbt.comp(payload);
  }

  sendCustomClick(client, id, payload) {
    client._op('customClickAction', { id, payload: payload === null ? null : nbt.toWire(payload) });
  }

  findButton(asked) {
    const buttons = this.buttons();
    if (typeof asked === 'number') {
      if (asked < 0 || asked >= buttons.length) {
        throw new Error('the dialog has buttons 0 to ' + (buttons.length - 1));
      }
      return buttons[asked];
    }
    const wanted = String(asked).trim().toLowerCase();
    const view = this.view();
    for (const entry of view.buttons) {
      if (entry.label.trim().toLowerCase() === wanted) {
        return buttons[entry.button];
      }
    }
    throw new Error('the dialog has no button labelled ' + asked + '; mc_dialog lists them');
  }

  // Presses a button (its number or its label) after setting the given inputs. Returns what the click did.
  click(client, asked, values) {
    if (this.open === null || this.open.root === null) {
      throw new Error('no dialog is open');
    }
    this.fill(values ?? {});
    const button = this.findButton(asked);
    const root = this.open.root;
    const action = button.tag.action?.value;
    let did = 'nothing: the button has no action';
    if (action !== undefined) {
      did = this.run(client, action);
    }
    const after = plain(root, 'after_action', AFTER_CLOSE);
    if (this.open !== null && this.open.root === root && after === AFTER_CLOSE) {
      this.open = null;
    }
    return did;
  }

  run(client, action) {
    const type = shortType(plain(action, 'type', ''));
    if (type === 'run_command') {
      return this.runCommand(client, plain(action, 'command', ''));
    }
    if (type === 'dynamic/run_command') {
      return this.runCommand(client, this.filledTemplate(plain(action, 'template', '')));
    }
    if (type === 'custom') {
      const id = plain(action, 'id', '');
      this.sendCustomClick(client, id, action.payload ?? null);
      return 'sent the custom click ' + id;
    }
    if (type === 'dynamic/custom') {
      const id = plain(action, 'id', '');
      this.sendCustomClick(client, id, this.dynamicPayload(action));
      return 'sent the custom click ' + id + ' with the inputs';
    }
    if (type === 'show_dialog') {
      const nested = action.dialog;
      if (nested !== undefined && nested.type === 'compound') {
        this.open = this.openOf(nested.value);
        this.opened++;
        return 'opened the dialog it carries';
      }
      return 'asked for a dialog from the server\'s registry, which the test player cannot draw';
    }
    if (CLIENT_ONLY.includes(type)) {
      return 'a client-only action (' + this.actionSummary({ action: { value: action } }) + '): nothing was sent';
    }
    return 'an action the test player does not know: ' + type;
  }

  runCommand(client, command) {
    let text = command;
    if (text.startsWith('/')) {
      text = text.slice(1);
    }
    client.sendCommand(text);
    return 'ran /' + text;
  }

  // Escape: runs the exit button when the dialog has one, then closes it. Refused where escape is turned off.
  escape(client) {
    if (this.open === null) {
      return null;
    }
    const view = this.view();
    if (this.open.root === null) {
      this.open = null;
      return 'closed';
    }
    if (!view.closesWithEscape) {
      throw new Error('this dialog does not close with escape; press one of its buttons');
    }
    let did = 'closed';
    for (const entry of view.buttons) {
      if (entry.exit) {
        did = this.click(client, entry.button, {});
      }
    }
    this.open = null;
    return did;
  }
}
