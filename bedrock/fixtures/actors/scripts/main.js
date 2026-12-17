import { world } from '@minecraft/server';

// Exercise script callbacks and persisted entity state independently of the
// component group that changes the collision box on the same interaction.
world.afterEvents.playerInteractWithEntity.subscribe(({ target }) => {
  if (target.typeId !== 'azaleajs:probe') return;
  const count = (target.getDynamicProperty('azaleajs:uses') ?? 0) + 1;
  target.setDynamicProperty('azaleajs:uses', count);
  target.nameTag = 'Probe ' + count;
});
