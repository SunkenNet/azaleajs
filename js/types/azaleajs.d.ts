// Types for azaleajs scripts. Print them with `azaleajs types -o azaleajs.d.ts` (or the MCP's types_snapshot)
// and reference them from a tsconfig or a `/// <reference path="azaleajs.d.ts" />` line.
//
// Scripts are ES modules. Bundled modules are imported as `azaleajs:<name>`: `azaleajs:client` is azalea's Client (one bot),
// `azaleajs:player` the verbs archetypes use on top of it, `azaleajs:bots` what an archetype or scenario file usually
// imports. `events`, `fs` and `path` are the same modules under Node's names.

declare module 'azaleajs:events' {
  export class EventEmitter {
    on(name: string, listener: (...args: any[]) => void): this;
    addListener(name: string, listener: (...args: any[]) => void): this;
    prependListener(name: string, listener: (...args: any[]) => void): this;
    once(name: string, listener: (...args: any[]) => void): this;
    prependOnceListener(name: string, listener: (...args: any[]) => void): this;
    off(name: string, listener: (...args: any[]) => void): this;
    removeListener(name: string, listener: (...args: any[]) => void): this;
    removeAllListeners(name?: string): this;
    emit(name: string, ...args: any[]): boolean;
    listeners(name: string): Function[];
    listenerCount(name: string): number;
    eventNames(): string[];
    setMaxListeners(count: number): this;
  }
  export function once(emitter: EventEmitter, name: string): Promise<any[]>;
  export default EventEmitter;
}

declare module 'azaleajs:vec3' {
  export class Vec3 {
    x: number;
    y: number;
    z: number;
    constructor(x: number, y: number, z: number);
    constructor(array: [number, number, number]);
    constructor(point: { x: number; y: number; z: number });
    set(x: number, y: number, z: number): this;
    update(other: Vec3): this;
    floored(): Vec3;
    floor(): this;
    rounded(): Vec3;
    offset(dx: number, dy: number, dz: number): Vec3;
    translate(dx: number, dy: number, dz: number): this;
    plus(other: Vec3): Vec3;
    minus(other: Vec3): Vec3;
    add(other: Vec3): this;
    subtract(other: Vec3): this;
    scaled(scalar: number): Vec3;
    scale(scalar: number): this;
    abs(): Vec3;
    volume(): number;
    modulus(other: Vec3): Vec3;
    distanceTo(other: Vec3): number;
    distanceSquared(other: Vec3): number;
    xzDistanceTo(other: Vec3): number;
    manhattanDistanceTo(other: Vec3): number;
    dot(other: Vec3): number;
    cross(other: Vec3): Vec3;
    norm(): number;
    normalize(): this;
    unit(): Vec3;
    equals(other: Vec3, error?: number): boolean;
    min(other: Vec3): Vec3;
    max(other: Vec3): Vec3;
    clone(): Vec3;
    toArray(): [number, number, number];
    toString(): string;
  }
  export function v(x?: number | string | [number, number, number], y?: number, z?: number): Vec3;
  export default v;
}

declare module 'azaleajs:text' {
  /** A chat component as the server sent it (azalea's FormattedText); toString() is its plain text. */
  export class FormattedText {
    constructor(json: string | object);
    json: any;
    toString(): string;
  }
  export function textOf(component: unknown): string;
  export function simplify(tag: unknown): any;
}

declare module 'azaleajs:registry' {
  export interface BlockData {
    id: number;
    name: string;
    displayName: string;
    hardness: number;
    resistance: number;
    diggable: boolean;
    boundingBox: 'block' | 'empty';
    minStateId: number;
    maxStateId: number;
    defaultState: number;
    transparent: boolean;
    requiresTool: boolean;
  }
  export interface ItemData {
    id: number;
    name: string;
    displayName: string;
    stackSize: number;
  }
  export interface FoodData extends ItemData {
    foodPoints: number;
  }
  export interface EntityData {
    id: number;
    name: string;
    displayName: string;
    category: string;
  }
  /** azalea's registries for the one version this client speaks. */
  export interface Registry {
    version: string;
    protocol: number;
    blocks: BlockData[];
    items: ItemData[];
    foods: FoodData[];
    entities: EntityData[];
    block(name: string): BlockData | null;
    blockById(id: number): BlockData | null;
    item(name: string): ItemData | null;
    food(name: string): FoodData | null;
    entity(name: string): EntityData | null;
  }
  export function registry(): Registry;
  export default registry;
}

declare module 'azaleajs:block' {
  import { Vec3 } from 'azaleajs:vec3';
  /** A block state at a position (azalea's BlockState) with what scripts ask of its block. */
  export class BlockState {
    /** The state id. */
    id: number;
    /** The block's registry name (azalea's BlockKind): 'stone', 'oak_log'... */
    kind: string;
    position: Vec3;
    properties: Record<string, string | number | boolean>;
    hardness: number;
    /** Whether a survival player can mine it at all. */
    diggable: boolean;
    /** 'empty' when nothing collides with it, else 'block'. */
    shape: 'block' | 'empty';
    fullCube: boolean;
    liquid: boolean;
    requiresTool: boolean;
    /** Set on a raycast's hit: the face name and the point. */
    face?: string;
    hit?: Vec3;
    /** mineflayer's names: the registry name (kind) and the numeric block id. */
    readonly name: string;
    readonly type: number | null;
    static fromId(id: number): BlockState | null;
    static fromJson(info: object, position?: { x: number; y: number; z: number }): BlockState | null;
    isAir(): boolean;
  }
  export default BlockState;
}

declare module 'azaleajs:item' {
  /** An item stack (azalea's ItemStack) with the slot it is in. */
  export class ItemStack {
    constructor(kind: string, count?: number);
    /** The item's registry name (azalea's ItemKind): 'bread', 'iron_sword'... */
    kind: string;
    count: number;
    displayName: string;
    maxStackSize: number;
    slot: number | null;
    customName: unknown;
    lore: unknown[];
    /** Food points when it is food, else null. */
    food: number | null;
    /** mineflayer's names: the registry name (kind) and the numeric item id. */
    readonly name: string;
    readonly type: number | null;
    static fromJson(json: object): ItemStack | null;
  }
  export default ItemStack;
}

declare module 'azaleajs:client' {
  import { EventEmitter } from 'azaleajs:events';
  import { Vec3 } from 'azaleajs:vec3';
  import { BlockState } from 'azaleajs:block';
  import { ItemStack } from 'azaleajs:item';
  import { Registry } from 'azaleajs:registry';
  export { Vec3 } from 'azaleajs:vec3';
  export { BlockState } from 'azaleajs:block';
  export { ItemStack } from 'azaleajs:item';
  export { FormattedText, textOf } from 'azaleajs:text';
  export { registry } from 'azaleajs:registry';

  export type Point = Vec3 | { x: number; y: number; z: number } | { position: Vec3 };
  /** What a survival player can reach. */
  export const REACH: number;

  /** azalea's path finder goals. */
  export abstract class Goal {
    toJson(): object;
  }
  export class BlockPosGoal extends Goal {
    constructor(position: Point);
  }
  export class RadiusGoal extends Goal {
    constructor(position: Point, radius?: number);
  }
  export class XZGoal extends Goal {
    constructor(x: number, z: number);
  }
  export class XZRadiusGoal extends Goal {
    constructor(x: number, z: number, radius?: number);
  }
  export class YGoal extends Goal {
    constructor(y: number);
  }
  export class InverseGoal extends Goal {
    constructor(goal: Goal);
  }
  export class OrGoal extends Goal {
    constructor(goals: Goal[]);
  }
  export class AndGoal extends Goal {
    constructor(goals: Goal[]);
  }

  export const WalkDirection: {
    readonly None: 'none';
    readonly Forward: 'forward';
    readonly Backward: 'backward';
    readonly Left: 'left';
    readonly Right: 'right';
    readonly ForwardLeft: 'forwardLeft';
    readonly ForwardRight: 'forwardRight';
    readonly BackwardLeft: 'backwardLeft';
    readonly BackwardRight: 'backwardRight';
  };
  export type WalkDirection = (typeof WalkDirection)[keyof typeof WalkDirection];
  export const SprintDirection: { readonly Forward: 'forward'; readonly ForwardLeft: 'forwardLeft'; readonly ForwardRight: 'forwardRight' };
  export type SprintDirection = (typeof SprintDirection)[keyof typeof SprintDirection];

  /** Another entity as the bot sees it, as of the last game tick. */
  export class Entity {
    /** The network id (azalea's MinecraftEntityId). */
    id: number;
    uuid: string | null;
    /** The registry name (azalea's EntityKind): 'zombie', 'player', 'item'... */
    kind: string;
    /** 'player', 'hostile', 'animal', 'water_creature', 'ambient', 'passive', 'object' or 'mob'. */
    category: string;
    username: string | null;
    customName: string | null;
    position: Vec3;
    velocity: Vec3;
    yRot: number;
    xRot: number;
    onGround: boolean;
    height: number;
    width: number;
    health: number | null;
    /** For a dropped item, its stack. */
    item: ItemStack | null;
    /** Another bot of this process. */
    isBot: boolean;
    /** False once it died or the server removed it. */
    alive: boolean;
    aimPoint(): Vec3;
  }

  /** The player's inventory or a container the server opened (azalea's Menu). */
  export class Menu {
    id: number;
    kind: string;
    title: string;
    titleJson: unknown;
    slots: (ItemStack | null)[];
    cursor: ItemStack | null;
    playerStart: number;
    playerEnd: number;
    hotbarStart: number;
    playerItems(): ItemStack[];
    containerItems(): ItemStack[];
    find(kind: string): ItemStack | null;
    count(kind: string): number;
    firstEmptySlot(): number | null;
  }

  export class World {
    getBlockState(point: Point): BlockState | null;
    findBlocks(kinds: string | string[], options?: { maxDistance?: number; count?: number; origin?: Point | null }): Vec3[];
    findBlock(kinds: string | string[], options?: { maxDistance?: number; origin?: Point | null }): BlockState | null;
    raycast(from: Point, to: Point): (BlockState & { face: string; hit: Vec3 }) | null;
    lineOfSight(pairs: [Vec3, Vec3][]): boolean[];
    loadedChunks(): [number, number][];
    chunk(chunkX: number, chunkZ: number): { x: number; z: number; sections: { y: number; palette: string[]; indices: number[] }[] };
  }

  /** azalea's ChatPacket: player, system (overlay is the action bar) or disguised chat. */
  export interface ChatPacket {
    message: string;
    json: unknown;
    kind: 'player' | 'system' | 'disguised';
    overlay: boolean;
    sender: string | null;
    content: string;
    whisper: boolean;
  }

  export interface JoinOptions {
    username: string;
    /** 'host:port'; else host and port, else the run's server. */
    address?: string;
    host?: string;
    port?: number;
    /** Sign the v1 bot handshake with this secret (hex or base64); else the run's. */
    handshakeSecret?: string;
    /** The host sent in the handshake; else the run's, else the server's. */
    handshakeHost?: string;
    auth?: 'offline' | 'microsoft';
    viewDistance?: number;
  }

  export interface ClientEvents {
    init: () => void;
    login: () => void;
    spawn: () => void;
    tick: () => void;
    chat: (packet: ChatPacket) => void;
    death: (data: { message: string }) => void;
    disconnect: (data: { reason: string; json: unknown; kicked: boolean }) => void;
    /** The client is gone (quit, kicked, connection lost); 'kicked: ...' when the server kicked it. */
    ended: (reason: string) => void;
    error: (error: Error) => void;
    addPlayer: (info: { username: string; uuid: string; gamemode: string; ping: number }) => void;
    removePlayer: (info: { username: string; uuid: string }) => void;
    updatePlayer: (info: { username: string; uuid: string; gamemode: string; ping: number }) => void;
    receiveChunk: (chunk: { x: number; z: number }) => void;
    addEntity: (entity: Entity) => void;
    removeEntities: (data: { ids: number[] }) => void;
    damageEvent: (data: { id: number; sourceId: number | null }) => void;
    blockUpdate: (update: { position: Vec3; state: BlockState }) => void;
    openScreen: (data: { id: number; type: string; title: string }) => void;
    containerOpen: (menu: Menu) => void;
    containerClose: (data: { id: number; menu: Menu | null }) => void;
    setHealth: (data: { health: number; food: number; saturation: number }) => void;
    [packet: string]: (...args: any[]) => void;
  }

  /** azalea's Client: one bot. */
  export class Client extends EventEmitter {
    static join(options: JoinOptions): Client;
    on<K extends keyof ClientEvents>(name: K, listener: ClientEvents[K]): this;
    once<K extends keyof ClientEvents>(name: K, listener: ClientEvents[K]): this;
    off<K extends keyof ClientEvents>(name: K, listener: ClientEvents[K]): this;
    time: { gameTime: number; dayTime: number };
    commands: { rootIndex: number; entries: object[] } | null;
    bossBars: Map<string, { title: string; progress: number; color: string }>;
    teams: Map<string, { name: string; members: Set<string>; prefix?: string; suffix?: string }>;
    raining: boolean;
    username(): string;
    entityId(): number | null;
    position(): Vec3;
    eyePosition(): Vec3;
    direction(): { yRot: number; xRot: number };
    viewVector(): Vec3;
    physics(): { velocity: Vec3; onGround: boolean; inWater: boolean; inLava: boolean; horizontalCollision: boolean };
    dimensions(): { width: number; height: number; eyeHeight: number };
    health(): number;
    hunger(): { food: number; saturation: number };
    experience(): { level: number; points: number; progress: number };
    airSupply(): number;
    gameMode(): string;
    dimension(): string | null;
    isDead(): boolean;
    isAlive(): boolean;
    ticksConnected(): number;
    tabList(): Map<string, { uuid: string; gameMode: string; latency: number; displayName: string }>;
    world(): World;
    entities(range?: number): Entity[];
    entity(id: number): Entity | null;
    nearestEntity(accepts?: (entity: Entity) => boolean, maxDistance?: number): Entity | null;
    blockLookingAt(range?: number): (BlockState & { face: string; hit: Vec3 }) | null;
    entityLookingAt(range?: number): Entity | null;
    canMine(block: BlockState | null): boolean;
    inventory(): Menu;
    openedContainer(): Menu | null;
    selectedHotbarSlot(): number;
    heldItem(): ItemStack | null;
    setSelectedHotbarSlot(slot: number): void;
    equip(kind: string): Promise<void>;
    throwItem(slot: number, count?: number): Promise<void>;
    dropHeld(all?: boolean): void;
    swapHands(): void;
    setCreativeSlot(slot: number, kind: string | null, count?: number): void;
    containerClick(slot: number, button?: number, mode?: number): Promise<void>;
    closeContainer(): void;
    openContainerAt(position: Point, timeoutMillis?: number): Promise<Menu | null>;
    waitForContainer(timeoutMillis?: number): Promise<Menu | null>;
    chat(message: string): void;
    /** Chat lines and commands waiting for vanilla's spam budget (+20 each, -1 a server tick, kick above 200). */
    pendingChat(): number;
    sendCommand(command: string): void;
    commandSuggestions(text: string, timeoutMillis?: number): Promise<string[]>;
    walk(direction: WalkDirection): void;
    sprint(direction?: SprintDirection): void;
    jump(): void;
    setJumping(jumping: boolean): void;
    setCrouching(crouching: boolean): void;
    stopMoving(): void;
    setDirection(yRot: number, xRot: number): void;
    lookAt(point: Point): Promise<void>;
    goto(goal: Goal, options?: { allowMining?: boolean }): Promise<{ reached: boolean; stalled?: boolean; position: Vec3 }>;
    startGoto(goal: Goal, options?: { allowMining?: boolean }): void;
    stopPathfinding(force?: boolean): void;
    pathfinderState(): { calculating: boolean; hasGoal: boolean; partial: boolean; path: [number, number, number][] };
    mine(position: Point): Promise<void>;
    stopMining(position?: Point): void;
    blockInteract(position: Point, face?: string): Promise<number>;
    placeBlock(against: Point, face?: string): Promise<BlockState | null>;
    startUseItem(): void;
    useItem(hand?: 'main' | 'off'): number;
    releaseUseItem(): void;
    consumeHeld(): Promise<void>;
    attack(entity: Entity | number): boolean;
    entityInteract(entity: Entity | number): boolean;
    swingArm(): void;
    respawn(): void;
    disconnect(): void;
    waitTicks(ticks?: number): Promise<void>;
    screenshot(options?: { width?: number; height?: number; fov?: number; reach?: number }): { png: string };
  }
  export default Client;
}

declare module 'azaleajs:runtime' {
  export function op(botId: number, name: string, args?: object): any;
  export function opAsync(botId: number, name: string, args?: object): Promise<any>;
  export function sleep(millis: number): Promise<void>;
  export const runtimeIndex: number;
}

declare module 'azaleajs:player' {
  import { EventEmitter } from 'azaleajs:events';
  import { Client, Entity, Menu, Goal } from 'azaleajs:client';
  import { BlockState } from 'azaleajs:block';
  import { ItemStack } from 'azaleajs:item';
  import { Vec3 } from 'azaleajs:vec3';
  import { Senses } from 'azaleajs:senses';

  export const BOT_PROTOCOL: string;
  export type Point = Vec3 | { x: number; y: number; z: number } | { position: Vec3 };

  export class Player extends EventEmitter {
    constructor(options: { name: string; host?: string; port?: number; handshakeHost?: string; handshakeSecret?: string; random?: () => number });
    name: string;
    /** The bot's random source: its own seeded stream under --seed (azaleajs:random), else Math.random. */
    random: () => number;
    /** The azalea client, for anything the verbs leave out. */
    client: Client;
    chat: { at: number; position: string; text: string }[];
    ended: boolean;
    endReason: string | null;
    joinedAt: number;
    commandTree: unknown;
    senses: Senses;
    readonly alive: boolean;
    join(timeoutMillis: number): Promise<this>;
    quit(): void;
    position(): Vec3;
    distanceTo(point: Point): number;
    health(): number;
    food(): number;
    heldItem(): string | null;
    items(): ItemStack[];
    itemNamed(kind: string): ItemStack | null;
    equip(kind: string): Promise<boolean>;
    selectSlot(slot: number): void;
    say(text: string): void;
    command(text: string): void;
    chatSince(sinceMillis: number): string[];
    saw(pattern: string | RegExp, sinceMillis?: number): boolean;
    waitForChat(pattern: string | RegExp, timeoutMillis?: number): Promise<string | null>;
    commandAndListen(text: string, waitMillis?: number): Promise<string[]>;
    availableCommands(): Promise<string[]>;
    /** Resolves 'arrived' or why it gave up. */
    goto(point: Point, range?: number, timeoutMillis?: number): Promise<string>;
    gotoXZ(x: number, z: number, range?: number, timeoutMillis?: number): Promise<string>;
    /** Walks to any azalea goal; resolves 'arrived', 'stopped', 'stalled', 'timeout' or 'not reached'. */
    walkTo(goal: Goal, timeoutMillis?: number): Promise<string>;
    /** A straight leg on the controls, no path finding (yRot in degrees, 0 = south); resolves the blocks covered. */
    walkStraight(yRot: number, millis: number, sprint?: boolean): Promise<number>;
    follow(entity: Entity, range?: number): void;
    stop(): void;
    randomPointNear(radius: number, around?: Point): Vec3;
    lookAt(point: Point): Promise<void>;
    lookAround(): Promise<void>;
    /** Walks one way ('forward', 'left'...) for a while. */
    step(direction: string, millis: number): Promise<void>;
    jump(): Promise<void>;
    entities(): Entity[];
    nearestEntity(accepts: (entity: Entity) => boolean, maxDistance?: number): Entity | null;
    nearestPlayer(maxDistance?: number, allowed?: Set<string> | null): Entity | null;
    nearestHostile(maxDistance?: number): Entity | null;
    nearestDroppedItem(maxDistance?: number): Entity | null;
    nearestNamed(names: string[], maxDistance?: number): Entity | null;
    attack(entity: Entity): Promise<boolean>;
    useEntity(entity: Entity): Promise<void>;
    blockAt(point: Point): BlockState | null;
    blockAtCursor(): BlockState | null;
    nearestBlock(kinds: string[], maxDistance?: number): BlockState | null;
    canReach(block: BlockState): boolean;
    dig(block: BlockState): Promise<boolean>;
    placeOn(below: BlockState): Promise<Vec3 | null>;
    useBlock(block: BlockState): Promise<void>;
    useHeldItem(): void;
    swing(): void;
    drop(kind: string, count?: number): Promise<boolean>;
    readonly openedContainer: Menu | null;
    waitForContainer(timeoutMillis?: number): Promise<Menu | null>;
    containerSlots(): { slot: number; kind: string; label: string; lore: string[]; count: number }[];
    clickSlot(slot: number, button?: number, mode?: number): Promise<void>;
    closeContainer(): void;
    /** mineflayer's control states: 'forward', 'back', 'left', 'right', 'jump', 'sprint', 'sneak'. */
    setControlState(control: ControlState, state: boolean): void;
    getControlState(control: ControlState): boolean;
    clearControlStates(): void;

    // Short names.
    /** Holds a control for a while, then lets go. */
    hold(control: ControlState, millis: number): Promise<void>;
    /** walkTo. */
    walk(goal: Goal, timeoutMillis?: number): Promise<string>;
    /** A jump back when a walk is stuck ('stuck'); nothing for any other reason. */
    nudgeWhenStuck(reason: string): void;
    /** openedContainer. */
    readonly openWindow: Menu | null;
    /** waitForContainer. */
    waitForWindow(timeoutMillis?: number): Promise<Menu | null>;
    /** containerSlots with `name` (the item's registry name) beside `kind`. */
    windowSlots(): { slot: number; name: string; kind: string; label: string; lore: string[]; count: number }[];
    /** closeContainer. */
    closeWindow(): void;
    /** A mineflayer-shaped facade of the bot (null before joining); the rest is on `client`. */
    readonly bot: MineflayerBot | null;
    /** A value every bot of the process shares. */
    sharedGet(key: string): any;
    sharedSet(key: string, value: any): void;
    sharedSetIfAbsent(key: string, value: any): any;
    sharedIncrement(key: string): number;
  }
  export type ControlState = 'forward' | 'back' | 'left' | 'right' | 'jump' | 'sprint' | 'sneak';

  /** The documented subset of mineflayer's `bot` that `player.bot` keeps: angles in mineflayer's radians (yaw 0 faces
   * north, counter-clockwise), items and entities azalea's. */
  export interface MineflayerBot {
    readonly username: string;
    readonly entity: { id: number; type: 'player'; username: string; position: Vec3; velocity: Vec3; onGround: boolean; isInWater: boolean; yaw: number; pitch: number; height: number; width: number };
    readonly health: number;
    readonly food: number;
    readonly foodSaturation: number;
    readonly oxygenLevel: number;
    readonly time: { time: number; timeOfDay: number; day: number; isDay: boolean; age: number };
    readonly game: { gameMode: string; dimension: string };
    readonly experience: unknown;
    readonly heldItem: ItemStack | null;
    readonly inventory: { id: 0; slots: (ItemStack | null)[]; items(): ItemStack[] };
    readonly currentWindow: Menu | null;
    readonly entities: Record<number, Entity>;
    readonly players: Record<string, { username: string; entity: Entity }>;
    /** minecraft-data's tables as mineflayer's bot.registry has them. */
    readonly registry: {
      version: { minecraftVersion: string; version: number };
      blocksByName: Record<string, import('azaleajs:registry').BlockData>;
      itemsByName: Record<string, import('azaleajs:registry').ItemData>;
      foodsByName: Record<string, import('azaleajs:registry').FoodData>;
      entitiesByName: Record<string, import('azaleajs:registry').EntityData>;
      blocks: Record<number, import('azaleajs:registry').BlockData>;
      items: Record<number, import('azaleajs:registry').ItemData>;
      foods: Record<number, import('azaleajs:registry').FoodData>;
      entities: Record<number, import('azaleajs:registry').EntityData>;
      blocksArray: import('azaleajs:registry').BlockData[];
      itemsArray: import('azaleajs:registry').ItemData[];
    };
    readonly world: { raycast(from: Point, direction: Point, range: number): BlockState | null };
    readonly pathfinder: { setGoal(goal: Goal | null): void; goto(goal: Goal): Promise<void>; stop(): void; isMoving(): boolean };
    /** node-minecraft-protocol's client: write() sends serverbound packets by their node-minecraft-protocol names. */
    readonly _client: { write(name: string, params?: Record<string, any>): void };
    chat(text: string): void;
    quit(): void;
    end(): void;
    setControlState(control: ControlState, state: boolean): void;
    getControlState(control: ControlState): boolean;
    clearControlStates(): void;
    look(yaw: number, pitch: number): Promise<void>;
    lookAt(point: Point): Promise<void>;
    attack(entity: Entity): unknown;
    activateItem(offHand?: boolean): void;
    deactivateItem(): void;
    swingArm(): void;
    setQuickBarSlot(slot: number): void;
    blockAt(point: Point): BlockState | null;
    blockAtCursor(maxDistance?: number): BlockState | null;
    entityAtCursor(maxDistance?: number): Entity | null;
    findBlock(options: { matching: number | string | (number | string)[] | ((block: BlockState) => boolean); maxDistance?: number; point?: Point }): BlockState | null;
    findBlocks(options: { matching: number | string | (number | string)[] | ((block: BlockState) => boolean); maxDistance?: number; count?: number; point?: Point }): Vec3[];
    canDigBlock(block: BlockState): boolean;
    dig(block: BlockState): Promise<void>;
    stopDigging(): void;
    placeBlock(referenceBlock: BlockState, faceVector: { x: number; y: number; z: number }): Promise<void>;
    activateBlock(block: BlockState): Promise<void>;
    activateEntity(entity: Entity): Promise<void>;
    equip(item: ItemStack | number | string, destination?: 'hand' | 'off-hand'): Promise<void>;
    unequip(destination?: 'hand'): Promise<void>;
    consume(): Promise<void>;
    toss(itemType: number | string, metadata: number | null, count: number | null): Promise<void>;
    tossStack(item: ItemStack): Promise<void>;
    clickWindow(slot: number, mouseButton: number, mode: number): Promise<void>;
    closeWindow(window?: Menu): void;
    tabComplete(text: string, assumeCommand?: boolean, sendBlockInSight?: boolean, timeout?: number): Promise<{ match: string; tooltip?: unknown }[]>;
    acceptResourcePack(): void;
    denyResourcePack(): void;
    on(name: string, listener: (...args: any[]) => void): this;
    once(name: string, listener: (...args: any[]) => void): this;
    off(name: string, listener: (...args: any[]) => void): this;
    removeListener(name: string, listener: (...args: any[]) => void): this;
    removeAllListeners(name?: string): this;
  }
  export function sleep(millis: number): Promise<void>;
  export function anyLineIncludes(lines: string[] | null, text: string): boolean;
  export function horizontalDistance(from: Point, to: Point): number;
  export function toVec3(point: Point): Vec3;
  export function itemLabel(item: ItemStack): string;
  export function itemLore(item: ItemStack): string[];
  export function textOf(value: unknown): string;
}

declare module 'azaleajs:senses' {
  import { Vec3 } from 'azaleajs:vec3';
  import { Entity } from 'azaleajs:client';
  import { ItemStack } from 'azaleajs:item';
  export interface Memory {
    id: number;
    entity: Entity;
    name: string;
    kind: 'player' | 'hostile' | 'item' | 'npc' | 'animal' | 'other';
    position: Vec3;
    seenAt: number;
    hurtMe: number;
    gone: boolean;
    visible: boolean;
    distance: number;
    danger: number;
  }
  export interface Perception {
    at: number;
    position: Vec3;
    health: number;
    healthFraction: number;
    food: number;
    air: number;
    onFire: boolean;
    inWater: boolean;
    isDay: boolean;
    hurtRecently: boolean;
    seen: Memory[];
    friends: Memory[];
    strangers: Memory[];
    hostiles: Memory[];
    npcs: Memory[];
    drops: Memory[];
    threats: Memory[];
    threat: Memory | null;
    threatDistance: number;
    attacker: Memory | null;
    disturbance: { kind: string; position: Vec3; at: number } | null;
    mention: { at: number; text: string; speaker: string; answered: boolean } | null;
    foodItem: ItemStack | null;
  }
  export class Senses {
    configure(options: object): void;
    perceive(friends: Set<string>): Perception;
    canSee(entity: Entity): boolean;
    foodItem(): ItemStack | null;
    mention: Perception['mention'];
  }
}

declare module 'azaleajs:archetype' {
  import { Player } from 'azaleajs:player';
  import { Perception, Senses } from 'azaleajs:senses';
  import { Client } from 'azaleajs:client';
  import { Report } from 'azaleajs:report';
  import { Vec3 } from 'azaleajs:vec3';

  export const TRAITS: ['aggression', 'courage', 'curiosity', 'sociability', 'greed', 'patience'];
  export type Traits = Record<(typeof TRAITS)[number], number>;
  export function neutralTraits(): Traits;
  export function clamp(value: number): number;
  /** A point option: 'x,y,z' or 'x,z', [x, y, z], { x, y, z }, or `<name>X`/`<name>Y`/`<name>Z`; y null when left out. */
  export function pointOption(options: Record<string, any>, name: string): { x: number; y: number | null; z: number } | null;
  /** An archetype's options: defaults, loadDefaults in a load-flavoured run, the Brain's or Mix's, then the run's. */
  export function optionsFor(archetype: { defaults: Record<string, any>; loadDefaults?: Record<string, any> }, run: RunContext, entryOptions?: Record<string, any>): Record<string, any>;

  /** What an archetype sees of its run. */
  export interface RunContext {
    options: Record<string, any>;
    /** The load flavour: a scenario with `load: true`, or the `load` option (see Archetype.loadDefaults). */
    load?: boolean;
    report: Report;
    /** The bot's random source: its own seeded stream under --seed (azaleajs:random), else Math.random. */
    readonly random?: () => number;
    readonly stopping: boolean;
    /** True between the player leaving and joining again (a session's rejoin). */
    readonly rejoining?: boolean;
    readonly botNames: string[];
    /** A bot of the run's archetype id and join order, or null. */
    botInfo?(name: string): { archetype: string; index: number | null } | null;
    checkText(botName: string, source: string, text: string): void;
    rejoin(): Promise<void>;
    /** The bot did what it was run for: it leaves, and the summary says why. */
    finish?(reason?: string): void;
    /** A follower's leader: of the 32 bots before this one on its runtime, the nearest in play that leads. */
    threadLeader?(): { name: string; player: Player } | null;
    /** The run the bot plays in (a Run, or the command line's run as this runtime sees it). */
    readonly shared?: SharedRun;
  }

  /** The run as its bots see it (`shared`): one object for every bot of the run. */
  export interface SharedRun {
    name: string;
    report: Report;
    allow: string[];
    checks: import('azaleajs:checks').Check[];
    host: string | null;
    port: number | null;
    /** Whether the bots sign the bot handshake (the secret stays out of scripts). */
    handshake?: boolean;
    handshakeHost: string | null;
    durationMillis: number | null;
    joinEveryMillis: number | null;
    readonly stopping: boolean;
    readonly botNames: string[];
    checkText(botName: string, source: string, text: string): void;
    echoesBots(text: string): boolean;
    rejoin(bot: object): Promise<void>;
    anyoneOnline(): boolean;
    stop(): Promise<void>;
    [key: string]: any;
  }

  /** A play style: setup once, step until the run stops, teardown once. */
  export class Archetype {
    static id: string;
    static description: string;
    static defaults: Record<string, any>;
    /** The load flavour's defaults (endless, tick-paced play for load tests), over `defaults` when the run is a load run. */
    static loadDefaults: Record<string, any>;
    constructor(player: Player, run: RunContext);
    player: Player;
    run: RunContext;
    report: Report;
    options: Record<string, any>;
    actions: number;
    errors: number;
    home: Vec3 | null;
    traits: Traits;
    perception: Perception | null;
    readonly id: string;
    readonly name: string;
    /** The player's azalea client. */
    readonly client: Client;
    /** The player's mineflayer-shaped bot facade (player.bot). */
    readonly bot: import('azaleajs:player').MineflayerBot | null;
    readonly stopping: boolean;
    readonly senses: Senses;
    setup(): Promise<void>;
    step(): Promise<void>;
    teardown(): Promise<void>;
    perceive(): Perception;
    utility(perception: Perception): number;
    enter(): Promise<void>;
    leave(): Promise<void>;
    interrupt(): void;
    onMessage(text: string): void;
    onDeath(): void;
    count(name: string, amount?: number): void;
    problem(kind: string, detail: string): void;
    checkText(source: string, text: string): void;
    expect(condition: unknown, kind: string, detail: string): boolean;
    act<T>(name: string, fn: () => Promise<T> | T): Promise<T | undefined>;
    pause(millis: number): Promise<void>;
    /** A number in [0, 1): the bot's own seeded stream under --seed, else Math.random. */
    random(): number;
    pauseBetween(min: number, max: number): Promise<void>;
    chance(probability: number): boolean;
    pick<T>(list: T[]): T;
    weighted<K extends string>(weights: Record<K, number>): K;
    otherBots(): Set<string>;
    /** What the run knows of one of its bots (archetype id, join order), or null. */
    botInfo(name: string): { archetype: string; index: number | null } | null;
    usePlayer(player: Player): void;
    /** The bot did what it was run for (a roam reached its target, a GOAP plan ended, the shelter stands): it leaves the
     * server, and a run whose bots all finished ends. */
    finish(reason?: string): void;
  }
  export function runArchetype(archetype: Archetype): Promise<void>;
}

declare module 'azaleajs:brain' {
  import { Archetype, Traits } from 'azaleajs:archetype';
  export class Brain extends Archetype {
    static personality: Partial<Traits>;
    static behaviours: { archetype: typeof Archetype; weight?: number; options?: Record<string, any> }[];
  }
  export function rollTraits(personality: Partial<Traits>, jitter: number, exact?: Partial<Traits> | null, random?: () => number): Traits;
}

/** `--seed`: every bot its own random stream, from the seed and its index in the run. */
declare module 'azaleajs:random' {
  /** seed * 0x9e3779b97f4a7c15 + index + session * 0x2545f4914f6cdd1d, mod 2^64. */
  export function streamSeed(seed: number | bigint | string, index: number, session?: number): bigint;
  /** Numbers in [0, 1) from a 64-bit seed (xoshiro128** seeded by splitmix64). */
  export function randomStream(seed64: bigint | number): () => number;
  /** The bot's stream when the run has a seed, else Math.random. */
  export function botRandom(seed: number | bigint | string | null | undefined, index: number, session?: number): () => number;
}

declare module 'azaleajs:mix' {
  import { Archetype } from 'azaleajs:archetype';
  export class Mix extends Archetype {
    static parts: { archetype: typeof Archetype; weight?: number; options?: Record<string, any> }[];
  }
}

declare module 'azaleajs:report' {
  /** report.mjs's Report: `new Report(name)` is a report of its own. */
  export class Report {
    constructor(scenarioName: string);
    scenario: string;
    count(name: string, amount?: number): void;
    counter(name: string): number;
    time(name: string, millis: number): void;
    problem(kind: string, bot: string, detail: string): void;
    addBot(summary: object): void;
    /** report.mjs's toJson: `allow` (problem kinds that do not fail the run) decides `passed`, the run's list when left out. */
    toJson(allow?: string[]): ReportJson;
    failures(allow?: string[]): { kind: string; count: number; examples: { bot: string; detail: string }[] }[];
    /** report.mjs's write: the JSON, indented, to a file. */
    write(file: string, allow?: string[]): void;
    /** report.mjs's summary table. */
    summary(allow?: string[]): string;
    /** Milliseconds since the epoch. */
    startedAt: number;
    finishedAt: number;
    readonly counters: Map<string, number>;
    /** report.mjs's running totals; toJson and summary give the average. The run's report has toJson's shape here. */
    readonly timings: Map<string, { count: number; total?: number; min?: number; max?: number; avgMillis?: number; minMillis?: number; maxMillis?: number }>;
    readonly problems: Map<string, { count: number; examples: { bot: string; detail: string }[] }>;
    readonly bots: ReportJson['bots'];
  }
  /** The process's report (the run's, shared by every runtime, written and printed by the command line). */
  export const report: Report;
  /** The process's report under a scenario name. */
  export function runReport(scenarioName: string): Report;
  /** A Report of its own whose writes also go to the process's report (a Run's). */
  export function forwardingReport(scenarioName: string): Report;
  export interface ReportJson {
    scenario: string;
    startedAt: string;
    seconds: number;
    passed: boolean;
    counters: Record<string, number>;
    timings: Record<string, { count: number; avgMillis: number; minMillis: number; maxMillis: number }>;
    problems: Record<string, { count: number; examples: { bot: string; detail: string }[] }>;
    bots: { name: string; archetype: string; joined: boolean; actions: number; errors: number; ended: string }[];
  }
}

declare module 'azaleajs:checks' {
  export interface Check {
    id: string;
    description: string;
    pattern: RegExp;
  }
  export const CHAT_CHECKS: Check[];
  export function failedChecks(text: string, checks: Check[], allow: string[]): Check[];
}

declare module 'azaleajs:run' {
  import { Archetype } from 'azaleajs:archetype';
  import { Check } from 'azaleajs:checks';
  import { Report } from 'azaleajs:report';

  /** The default export of a scenario module. */
  export interface Scenario {
    name?: string;
    description?: string;
    duration?: string | number;
    joinEveryMillis?: number;
    /** Where the bots go when the command line names no server. */
    server?: string;
    /** The bots are <namePrefix><index> (default bot_). */
    namePrefix?: string;
    /** Run the archetypes' load flavour (`loadDefaults`). */
    load?: boolean;
    bots: { archetype: string | typeof Archetype; count?: number; options?: Record<string, any> }[];
    allow?: string[];
    checks?: Check[];
    after?(report: Report, bots: { name: string; archetype: string; joined: boolean; actions: number; errors: number; ended: string }[]): Promise<void> | void;
  }
  /** A scenario run from a script: joins its bots one after another, plays, stops, checks; start() resolves whether it passed. */
  export class Run {
    constructor(scenario: Scenario, settings?: { server?: string; duration?: string | number; joinEvery?: string | number; handshakeHost?: string });
    scenario: Scenario;
    name: string;
    report: Report;
    allow: string[];
    durationMillis: number;
    joinEveryMillis: number;
    stopping: boolean;
    botNames: string[];
    /** The Run's server (else null: the command line's) and handshake host. */
    host: string | null;
    port: number | null;
    handshakeHost: string | null;
    /** Its bots' records ({ name, archetypeId, archetype, player, joined, ... }), as after(report, bots) gets them. */
    bots: object[];
    rejoin(bot: object): Promise<void>;
    plan(archetypes: Map<string, typeof Archetype>): { name: string; archetype: typeof Archetype; options: Record<string, any> }[];
    start(archetypes?: Map<string, typeof Archetype> | null): Promise<boolean>;
    stop(): Promise<void>;
    anyoneOnline(): boolean;
    checkText(botName: string, source: string, text: string): void;
  }
  export function parseDuration(value: string | number): number;
  export function resolveArchetype(value: string | typeof Archetype, archetypes: Map<string, typeof Archetype>): typeof Archetype;
  export function parseMix(text: string): { id: string; weight: number }[];
  export function pickFromMix(weights: { id: string; weight: number }[], index: number): string;
  /** `<prefix><index>`, at most 16 characters. */
  export function botName(prefix: string, index: number): string;
  export const NAME_PREFIX: string;
  export const JOIN_EVERY_MILLIS: number;
}

declare module 'azaleajs:goap' {
  import { Archetype } from 'azaleajs:archetype';
  import { Client } from 'azaleajs:client';
  import { Player } from 'azaleajs:player';
  import { Perception } from 'azaleajs:senses';
  import { Vec3 } from 'azaleajs:vec3';
  export const Predicates: {
    LOW_HEALTH: 'lowHealth'; CRITICAL_HEALTH: 'criticalHealth'; HUNGRY: 'hungry'; STARVING: 'starving'; HAS_FOOD: 'hasFood';
    HAS_WEAPON: 'hasWeapon'; INVENTORY_FULL: 'inventoryFull'; NEAR_HOSTILE: 'nearHostile'; CAN_SEE_HOSTILE: 'canSeeHostile';
    AT_OBJECTIVE: 'atObjective'; HAS_POI: 'hasPoi'; HAS_MINEABLE: 'hasMineable';
  };
  export const Facts: {
    HEALTH: 'health'; FOOD: 'food'; DIST_TO_HOSTILE: 'distToHostile'; DIST_TO_OBJECTIVE: 'distToObjective';
    VISIBLE_HOSTILES: 'visibleHostiles'; DIST_TO_BLOCK: 'distToBlock';
  };
  /** The built-in controllers' ids. */
  export const Controllers: { MOVE_TO: 'moveTo'; ATTACK: 'attack'; EAT: 'eat'; FLEE: 'flee'; MINE: 'mine'; WANDER: 'wander' };
  /** What a controller's tick answers. */
  export const ControllerStep: { RUNNING: 'running'; DONE: 'done'; FAILED: 'failed' };
  /** What a utility goal's tick answers. */
  export const Status: { RUNNING: 'running'; COMPLETE: 'complete'; FAILED: 'failed' };
  /** Predicate names to small ids, shared by every brain. */
  export class PredicateRegistry {
    static shared(): PredicateRegistry;
    id(name: string): number;
    name(id: number): string;
    count(): number;
  }
  /** What the sensors write and the planner reads: predicates (by name or id) and numeric facts. */
  export class Blackboard {
    has(predicate: number | string): boolean;
    set(predicate: number | string, value: boolean): void;
    fact(key: string, fallback?: number): number;
    setFact(key: string, value: number): void;
    clear(): void;
    copyInto(other: Blackboard): void;
    toJson(): { predicates: string[]; facts: Record<string, number> };
  }
  export class ActionSpec {
    requires(predicate: number | string): this;
    requiresNot(predicate: number | string): this;
    adds(predicate: number | string): this;
    deletes(predicate: number | string): this;
    controller(id: string): this;
    param(value: unknown): this;
  }
  export class GoalSpec extends ActionSpec {}
  /** The keys a scripted controller holds for the tick. */
  export class MovementCommand {
    yaw: number; forward: number; strafe: number; jump: boolean; sprint: boolean; sneak: boolean;
    reset(): void;
    moving(): boolean;
  }
  /** What sensors, controllers and utility goals get. */
  export class ControllerContext {
    readonly archetype: GoapBrain;
    readonly client: Client;
    readonly player: Player;
    readonly home: Vec3;
    readonly intent: { objective: Vec3 | null; mineable: unknown; arrivalRadius?: number | null };
    readonly blackboard: Blackboard;
    readonly movement: MovementCommand;
  }
  /** A class with these methods is a goal. */
  export interface Goal {
    id(): string;
    define(spec: GoalSpec): void;
    insistence(blackboard: Blackboard): number;
  }
  /** A class with these methods is an action. */
  export interface Action {
    id(): string;
    define(spec: ActionSpec): void;
    cost(blackboard: Blackboard): number;
  }
  /** A class with this method is a sensor. */
  export interface Sensor {
    sense(perception: Perception, ctx: ControllerContext, out: Blackboard): void;
  }
  /** A class with these methods is a controller. */
  export interface Controller {
    id(): string;
    start(ctx: ControllerContext): void;
    tick(ctx: ControllerContext): string;
    stop(ctx: ControllerContext): void;
  }
  /** A class with utility() and tick() is a utility goal: run when no goal wants anything. */
  export interface UtilityGoal {
    id?(): string;
    utility(ctx: ControllerContext): number;
    tick(ctx: ControllerContext): string;
    applicable?(ctx: ControllerContext): boolean;
    start?(ctx: ControllerContext): void;
    stop?(ctx: ControllerContext): void;
    minCooldownMs?(): number;
  }
  /** Backward A* from the goal's conditions to the blackboard. */
  export function plan(blackboard: Blackboard, goal: unknown, actions: unknown[], budget?: number): { steps: { id: string }[]; cost: number; expanded: number } | null;
  export const BrainProfiles: Record<'default' | 'forager' | 'skirmisher', { controllers: string[]; sensors: string[] }>;
  export function brainProfile(name: string): { controllers: string[]; sensors: string[] };
  export function registerModule(exports: Record<string, unknown>, source?: string): { name: string; kind: string }[];
  export function register(...classes: Function[]): { name: string; kind: string }[];
  /** Imports each module (or every .ts file of a folder) and registers its GOAP classes. */
  export function loadScripts(specifiers: string[] | string): Promise<{ name: string; kind: string }[]>;
  /** Imports the changed scripts again, unregisters the removed ones, and rebuilds every running brain's domain. */
  export function reloadScripts(changed?: string[], removed?: string[]): Promise<{ updated: number; failures: string[]; scripted: Record<string, { name: string; source: string }[]>; counts: Record<string, number> }>;
  export function scriptCounts(): Record<'goals' | 'actions' | 'sensors' | 'controllers' | 'utilityGoals', number>;
  export function scriptedSummary(): Record<'goals' | 'actions' | 'sensors' | 'controllers' | 'utilityGoals', { name: string; source: string }[]>;
  export class GoapBrain extends Archetype {}
  export class Autonomous extends GoapBrain {}
}

/** Tick-paced play routines, for the archetypes' load flavour: block classes, what to dig, walks on the keys, routes,
 * tunnels and where a builder puts its next block. */
declare module 'azaleajs:routines' {
  import { Archetype } from 'azaleajs:archetype';
  import { Goal } from 'azaleajs:client';
  import { Vec3 } from 'azaleajs:vec3';
  export const TICK_MILLIS: number;
  export const REACH: number;
  /** Degrees one mouse count turns at vanilla's default sensitivity (0.15). */
  export const DEGREES_PER_COUNT: number;
  /** Turns the eyes towards yaw, pitch by at most the bot's turn speed a tick, in whole mouse counts; true once there. */
  export function aim(archetype: Archetype, yaw: number, pitch: number, ticks?: number): boolean;
  /** What a block state is to a body: open, water, lava, dangerous, diggable (and how long by hand), a log, an ore... */
  export interface Terrain {
    name: string; loaded: boolean; air: boolean; open: boolean; water: boolean; lava: boolean; danger: boolean; tall: boolean;
    diggable: boolean; needsTool: boolean; digTicks: number; log: boolean; leaves: boolean; ore: boolean; ground: boolean;
  }
  export function terrainOf(stateId: number): Terrain;
  export function feetOf(player: import('azaleajs:player').Player): Vec3;
  /** The block worth digging within `radius` ('any', 'ground' or 'log'), or null. */
  export function findDig(archetype: Archetype, radius: number, want: 'any' | 'ground' | 'log'): Vec3 | null;
  export function idleTicks(archetype: Archetype, ticks: number, options?: { look?: boolean; onTick?: () => void }): Promise<void>;
  /** The wander task on the keys; resolves the blocks covered. */
  export function wanderTicks(archetype: Archetype, ticks: number, options?: { onTick?: () => void }): Promise<number>;
  export function goRoute(archetype: Archetype, goal: Goal, ticks: number, options?: { allowMining?: boolean }): Promise<string>;
  export function lostWalk(archetype: Archetype): Promise<boolean>;
  export function exploreLeg(archetype: Archetype, min: number, max: number, options?: { radius?: number; home?: Vec3 | null }): Promise<string | undefined>;
  export function digTask(archetype: Archetype, position: Vec3, ticks: number, options?: { allowMining?: boolean; pickUp?: boolean }): Promise<boolean>;
  /** A tunnel along the heading; resolves the steps walked. */
  export function tunnel(archetype: Archetype, options?: { minY?: number; ticks?: number }): Promise<number>;
  /** The builder's next block round `anchor`, or null. */
  export function findPlace(archetype: Archetype, anchor: Vec3): { target: Vec3; against: Vec3; face: string } | null;
}

declare module 'azaleajs:squad' {
  import { Archetype } from 'azaleajs:archetype';
  export function smallShelter(): { id: string; steps: { x: number; y: number; z: number; item: string }[] };
  export function rolesFor(goal: 'build' | 'defend' | 'gather' | 'raid' | 'idle', size: number): string[];
  export class SquadMember extends Archetype {}
}

declare module 'azaleajs:bots' {
  import { Archetype as PremadeBase } from 'azaleajs:archetype';
  export * from 'azaleajs:archetype';
  export * from 'azaleajs:brain';
  export * from 'azaleajs:mix';
  export { Senses } from 'azaleajs:senses';
  export { Player, BOT_PROTOCOL, anyLineIncludes, sleep, toVec3, itemLabel, itemLore, textOf } from 'azaleajs:player';
  export { Report } from 'azaleajs:report';
  export { Run, parseDuration, resolveArchetype, parseMix, pickFromMix, botName } from 'azaleajs:run';
  export { CHAT_CHECKS } from 'azaleajs:checks';
  /** The v1 bot handshake host for a bot of this name, signed with `secret` (hex or base64). */
  export function handshakeHost(secret: string, host: string, username: string): string;
  export const PREMADE: (typeof import('azaleajs:archetype').Archetype)[];
  /** The premade archetypes, to extend. */
  export class Brawler extends PremadeBase {}
  export class Builder extends PremadeBase {}
  export class Casual extends PremadeBase {}
  export class Chaos extends PremadeBase {}
  export class Chatter extends PremadeBase {}
  export class Clicker extends PremadeBase {}
  export class Commander extends PremadeBase {}
  export class Eat extends PremadeBase {}
  export class Explorer extends PremadeBase {}
  export class Fighter extends PremadeBase {}
  export class Flee extends PremadeBase {}
  export class Follower extends PremadeBase {}
  export class Fuzzer extends PremadeBase {}
  export class Gatherer extends PremadeBase {}
  export class Hide extends PremadeBase {}
  export class Hopper extends PremadeBase {}
  export class Hunter extends PremadeBase {}
  export class Idler extends PremadeBase {}
  export class Investigate extends PremadeBase {}
  export class Miner extends PremadeBase {}
  export class Scout extends PremadeBase {}
  export class Socialite extends PremadeBase {}
  export class Survivor extends PremadeBase {}
  export class Wanderer extends PremadeBase {}
  export class Idle extends PremadeBase {}
  export class Afk extends PremadeBase {}
  export class Lumberjack extends PremadeBase {}
  export class Crowd extends PremadeBase {}
}

declare module 'azaleajs:fs' {
  export function readFileSync(path: string, encoding?: string): string;
  export function writeFileSync(path: string, text: string): void;
  export function appendFileSync(path: string, text: string): void;
  export function existsSync(path: string): boolean;
  export function readdirSync(path: string): string[];
}

declare module 'azaleajs:path' {
  export function join(...parts: string[]): string;
  export function dirname(path: string): string;
  export function basename(path: string, extension?: string): string;
  export function extname(path: string): string;
  export function resolve(...parts: string[]): string;
}

declare module 'azaleajs:handshake' {
  /** The server address a bot sends in its handshake with the v1 token: the host, a 0x01 byte, then the token. */
  export function handshakeHost(secret: string, host: string, username: string): string;
}

declare const process: {
  env: Record<string, string | undefined>;
  argv: string[];
  exitCode?: number;
  exit(code?: number): never;
  cwd(): string;
  on(name: 'SIGINT' | 'SIGTERM' | string, listener: (...args: any[]) => void): void;
};

declare const console: {
  log(...values: unknown[]): void;
  info(...values: unknown[]): void;
  warn(...values: unknown[]): void;
  error(...values: unknown[]): void;
  debug(...values: unknown[]): void;
};
