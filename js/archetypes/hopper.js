// A player who keeps leaving and coming back: stays a while, quits (sometimes mid-walk), and joins again with the
// same name, and runs `switchCommands` (such as /hub) between visits when the gamemode has them. It tests join and
// quit handling, saving and loading player data, and transfers between instances.
import { Archetype } from 'azaleajs:archetype';

export class Hopper extends Archetype {

  static id = 'hopper';
  static description = 'leaves and rejoins over and over, sometimes mid-walk; runs switchCommands between visits';
  static defaults = { stayMillis: 15000, switchCommands: [] };

  async step() {
    await this.pauseBetween(this.options.stayMillis / 2, this.options.stayMillis * 1.5);
    if (this.stopping) {
      return;
    }
    if (this.options.switchCommands.length > 0 && this.chance(0.5)) {
      const line = this.pick(this.options.switchCommands);
      await this.act('switch', () => this.player.commandAndListen(line, 3000));
      return;
    }
    if (this.chance(0.5)) {
      const point = this.player.randomPointNear(16, this.home);
      this.player.gotoXZ(point.x, point.z, 1, 10000);
      await this.pause(700);
      this.count('quit-mid-walk');
    }
    await this.act('rejoin', () => this.run.rejoin(this));
  }
}
