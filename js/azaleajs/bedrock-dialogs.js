// What a Bedrock server puts in front of a player (forms, NPC dialogues, data driven screens, signs to write, the death
// screen), with the same methods as the Java dialogs (azaleajs:dialogs), for the mc_dialog tools. The client reads and
// answers them itself (Client.dialog, answerDialog, closeDialog).

export class BedrockDialogs {
  constructor() {
    this.client = null;
    // How many the server has shown.
    this.opened = 0;
    this.listeners = [];
  }

  attach(client) {
    this.client = client;
    client.on('bedrockDialog', ({ opened }) => {
      this.opened = opened;
      const view = this.view();
      if (view !== null) {
        for (const listener of this.listeners) {
          listener(view);
        }
      }
    });
  }

  // Calls back with the view of each one the server shows; returns the function that stops it.
  onOpen(listener) {
    this.listeners.push(listener);
    return () => {
      this.listeners = this.listeners.filter((kept) => kept !== listener);
    };
  }

  view() {
    return this.client.dialog();
  }

  click(client, button, values) {
    return client.answerDialog({ button, values }).did;
  }

  escape(client, busy = false) {
    return client.closeDialog({ busy })?.did ?? null;
  }
}
