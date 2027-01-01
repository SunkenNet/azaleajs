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
  /** Which tools mine a block, from vanilla's tool components; `ticks` is an unenchanted dig on the ground. */
  export interface MiningData {
    block: string;
    hardness: number;
    requiresTool: boolean;
    handTicks: number | null;
    /** Correct tools (the block drops with them) first, then the fastest. */
    tools: { item: string; speed: number; correct: boolean; ticks: number | null }[];
  }
  /** Where a recipe is made: 'inventory' is the 2x2 grid (a crafting table works too). */
  export type Station = 'inventory' | 'crafting_table' | 'furnace' | 'blast_furnace' | 'smoker' | 'campfire' | 'stonecutter' | 'smithing_table';
  /** A recipe from the server jar, tags expanded to items (names without the namespace). */
  export interface Recipe {
    id: string;
    /** 'crafting_shaped', 'crafting_shapeless', 'crafting_transmute', 'smelting', 'blasting', 'smoking', 'campfire_cooking', 'stonecutting', 'smithing_transform'. */
    type: string;
    station: Station;
    group?: string;
    result: { item: string; count: number };
    /** One entry per item put in (shaped: the pattern's cells in reading order), each the items that may go there. */
    ingredients: string[][];
    /** The ingredients totalled: so many of any of `items`. */
    needs: { items: string[]; count: number }[];
    /** Shaped recipes: the rows, their symbols' items, the size. */
    pattern?: string[];
    key?: Record<string, string[]>;
    width?: number;
    height?: number;
    /** Cooking recipes, in ticks. */
    cookingTime?: number;
    experience?: number;
  }
  /** One loot outcome: how many per roll and how likely at all. */
  export interface Drop {
    item: string;
    min: number;
    max: number;
    chance: number;
  }
  export interface AdvancementData {
    id: string;
    parent: string | null;
    title: string | null;
    description: string | null;
    icon: string | null;
    frame: 'task' | 'goal' | 'challenge' | null;
    hidden: boolean;
    /** criterion name -> its trigger ('inventory_changed'...). */
    criteria: Record<string, string>;
    /** Every group needs one of its criteria done. */
    requirements: string[][];
    /** What each criterion asks, as the jar has it (an inventory_changed's `items`, a kill's `entity`...). */
    conditions: Record<string, any>;
  }
  /** azalea's registries for the one version this client speaks, and the server jar's game data (read on first use). */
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
    mining(block: string): MiningData | null;
    recipesFor(item: string): Recipe[];
    recipes(): { id: string; type: string; result: { item: string; count: number } }[];
    recipe(id: string): Recipe | null;
    /** What breaking the block with `tool` (null: the hand) drops; [] when it needs a correct tool and this is not one. */
    dropsOf(block: string, tool?: string | null, options?: { silkTouch?: boolean }): Drop[];
    entityDrops(entity: string, options?: { killedByPlayer?: boolean }): Drop[];
    lootOf(table: string): Drop[];
    sourcesOf(item: string): { recipes: string[]; blocks: string[]; entities: string[] };
    /** A tag's members, nested tags expanded; null for no such tag. */
    tag(name: string, registryName?: string): string[] | null;
    inTag(name: string, tagName: string, registryName?: string): boolean;
    tags(registryName?: string): string[];
    advancements(options?: { all?: boolean }): AdvancementData[];
    advancement(id: string): AdvancementData | null;
    biomes(): string[];
    structures(): string[];
    translate(key: string): string | null;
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
    /** Wear: damage taken of maxDamage, for tools, weapons and armour (null for the rest). */
    damage: number | null;
    maxDamage: number | null;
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

  /** A Bedrock client entity as the headless client animates it. Positions are world coordinates. */
  export interface BedrockModel {
    entity: string;
    render_controllers: string[];
    geometry: string[];
    textures: string[];
    /** The pack each texture file came from, after pack precedence. */
    texture_packs: string[];
    controllers: Record<string, { state: string; time: number; entered: number; blending_from?: string }>;
    animations: { name: string; time: number; weight: number }[];
    variables: Record<string, number | string>;
    /** Bone pivots and geometry locators. */
    landmarks: Record<string, [number, number, number]>;
    /** The world direction each locator's front (its -Z) points, after bone and locator rotations. */
    locator_facing?: Record<string, [number, number, number]>;
    quads: number;
    /** The latest animation events (timeline scripts, particle and sound effects), oldest first; time is the actor's life time in seconds. A sound a pack defines in sound_definitions.json names the file picked by weight, whether a pack ships it and whether the client's mixer played it. */
    events?: { kind: 'timeline' | 'particle' | 'sound'; name: string; animation: string; time: number; file?: string; present?: boolean; played?: boolean }[];
    /** Why no model was drawn (the collision box is drawn instead). */
    fallback?: string;
    problems?: string[];
  }

  /** An animation that the server started on a Bedrock entity (AnimateEntity). */
  export interface BedrockPlayedAnimation {
    animation: string; controller: string; next_state: string; stop_expression: string; stop_version: number; blend_out: number;
    /** The client tick it came at, and how long it has played. */
    tick: number; seconds: number;
    state: 'waiting' | 'playing' | 'fading' | 'ended' | 'no model' | 'unknown animation';
  }

  /** An item as Bedrock has it. */
  export interface BedrockItem {
    identifier: string; count: number; damage?: number; custom_name?: string; display_name?: string; lore?: string[]; enchanted?: boolean;
    /** The id of a map, for readMap. */
    map?: string; can_break?: string[]; can_place_on?: string[];
    /** For an item in a hand or worn: whether an attachable of a pack draws it, and its model. */
    attachable?: boolean; model?: BedrockModel; problem?: string;
  }

  /** Everything a Bedrock client knows of an entity. Unique ids are strings: they use all 64 bits. */
  export interface BedrockEntity {
    runtime_id: number; unique_id: string; type: string; name: string;
    position: [number, number, number]; velocity: [number, number, number]; yaw: number; pitch: number; head_yaw: number; on_ground: boolean;
    width: number; height: number; scale?: number; health?: number; max_health?: number;
    variant: number; mark_variant: number; skin_id: number; color: number; color_2: number;
    custom_name?: string;
    /** Names of the flags that are set: 'on_fire', 'sneaking', 'baby'... */
    flags: string[]; invisible: boolean;
    name_tag?: { text: string; below?: string; visible: boolean; always: boolean; sneaking: boolean };
    equipment?: Partial<Record<'main_hand' | 'off_hand' | 'head' | 'chest' | 'legs' | 'feet' | 'body', BedrockItem>>;
    item?: BedrockItem; painting?: string;
    effects?: BedrockEffect[];
    riding?: string; passengers?: string[]; seat?: [number, number, number]; passenger_of_block?: [number, number, number];
    played_animations?: BedrockPlayedAnimation[];
    /** What lately happened to it: 'hurt', 'swing', 'love_hearts'..., oldest first. */
    actor_events?: { event: string; data: number; tick: number }[];
    emote?: string; attributes?: Record<string, number>;
    properties?: Record<string, number | boolean | string>; model?: BedrockModel;
  }
  /** ticks is -1 for an effect without an end. */
  export interface BedrockEffect { id: number; name: string; amplifier: number; ticks: number; particles: boolean; ambient: boolean }

  /** What is open in front of a Bedrock player, in the words of the mc_dialog tool. */
  export interface BedrockDialog {
    kind: 'form' | 'npc' | 'screen' | 'sign' | 'death';
    title: string; body: string[];
    /** Of a form: 'form' (buttons), 'modal' (two buttons) or 'custom_form' (inputs). */
    type?: string; form_id?: number; settings?: boolean; scene?: string; screen?: string;
    /**
     * type is 'input' (a text), 'toggle', 'slider', 'dropdown' or 'step_slider'. A dropdown's value is the number of an
     * option in a form, and the value of one of its items in a data driven screen; selected is what it shows.
     */
    inputs: {
      key: string; type: string; label: string; value: unknown; options?: string[]; selected?: string; items?: BedrockScreenItem[];
      min?: number; max?: number; step?: number; placeholder?: string; description?: string; tooltip?: string;
      /** A client does not let the player use it, and answerDialog refuses it. */
      disabled?: boolean;
      part?: string; variable?: string;
    }[];
    buttons: { button: number; label: string; image?: { type: string; data: string } | BedrockScreenImage | null; action?: string; part?: string; description?: string; tooltip?: string; disabled?: boolean }[];
    /** The pictures of a data driven screen. */
    images?: BedrockScreenImage[];
  }
  export interface BedrockScreenItem { value: number; label: string; description?: string }
  /** width is the share of the form's width; found is false when no pack of the server has the picture. */
  export interface BedrockScreenImage { type: 'path'; data: string; pack: string; width: number; found: boolean }

  /** A data driven screen as the variables of the data store make it. */
  export interface BedrockScreen {
    screen: string; form_id: number; data_instance?: number; title: string;
    /** The X in the corner. */
    top_close_button: boolean;
    /** How the names of its variables start. */
    variables: string;
    /** What cannot be read, or not as a client would expect it. Empty for a good screen. */
    problems: string[];
    elements: {
      /** 'layout[3]', 'closeButton', 'body' or 'button1'. */
      part: string;
      /** From the variable that ends in _visible: header, label, divider, spacer, button, toggle, slider, dropdown, textfield, image. */
      type: string;
      visible: boolean; disabled: boolean; text?: string; description?: string; tooltip?: string;
      value?: string | number | boolean; items?: BedrockScreenItem[]; range?: { min: number; max: number; step: number }; image?: BedrockScreenImage;
      /** The variable that counts its clicks, and the one that holds its value. */
      press?: string; set?: string;
      problem?: string; fields: Record<string, string | number | boolean>;
    }[];
  }

  /** A part of a screen as the client lays it out. Places and sizes are in pixels of the interface. */
  export interface BedrockPart {
    /** As the UI files call it. */
    name: string;
    type: string;
    x: number; y: number; width: number; height: number;
    layer?: number; alpha?: number;
    /** Of a label. shown is what is left of a text that is cut. */
    text?: string; shown?: string;
    texture?: string;
    /** Which part of the client draws it. */
    renderer?: string;
    /** What a click on it does. */
    button?: string;
    /** Its places in collections, such as { form_buttons: 2 } or { container_items: 10 }. */
    index?: Record<string, number>;
  }
  export interface BedrockLayout {
    /** namespace.name of the screen. */
    screen: string; size: [number, number]; cursor: [number, number]; parts: BedrockPart[];
    /** Bindings of the server's packs that this program has no value for. */
    unknown_bindings: string[];
  }
  /** hover_text is the text that shows beside the mouse. */
  export interface BedrockPointed { screen: string; cursor: [number, number]; over: BedrockPart | null; hover_text?: string }

  /** What a debug build of the client would stop at, while the released one goes on. */
  export interface BedrockAssert {
    /** The packet that brought it. */
    packet: string;
    /** The player, entity or control it is about. */
    subject: string; reason: string; tick: number;
  }

  export interface BedrockSlot {
    /** 'inventory' has 0-8 for the hotbar and 9-35 for the rest. */
    container: 'inventory' | 'hotbar' | 'armor' | 'offhand' | 'cursor' | 'window' | 'crafting';
    slot: number;
  }

  /** How often each packet came, which of them this client ignores or does not know, and those it could not decode. */
  export interface BedrockPackets { received: Record<string, number>; ignored: string[]; errors: string[] }

  export interface BedrockHud {
    health: number; food: number; saturation: number; absorption: number; held_slot: number;
    experience: { level: number; progress: number };
    /** Times in ticks; alpha is how much of it shows now. */
    title: { text: string; subtitle: string; fade_in: number; stay: number; fade_out: number; visible: boolean; alpha: number; age?: number };
    action_bar: { text: string; visible: boolean }; popup: { text: string; visible: boolean }; jukebox: { text: string; visible: boolean };
    tip: { text: string; visible: boolean }; item_text: { name: string; effects: string; visible: boolean };
    toasts: { title: string; message: string; age: number }[];
    boss_bars: { id: string; title: string; progress: number; color: string; overlay: string }[];
    /** By display slot: 'sidebar', 'list', 'belowname'. */
    scoreboard: Record<string, { objective: string; title: string; criteria: string; order: 'ascending' | 'descending'; lines: { name: string; score: number; kind: string }[] }>;
    effects: BedrockEffect[];
    /** HUD elements the server hides, and inputs it locks. */
    hidden: string[]; input_locks: string[]; input_lock_bits: number;
    locator_bar: { waypoints: Record<string, { visible: boolean; position?: [number, number, number]; dimension: number; texture?: string; color: string; entity?: string }>; players: Record<string, [number, number, number]> };
    forms_open: number; dialogs_opened: number;
  }

  /** What bedrockState(topics) answers. Topics without a shape here are described by what they hold. */
  export interface BedrockTopics {
    /** Every entity in full. */
    actors: BedrockEntity[];
    asserts: BedrockAssert[];
    audio: { playing: string[]; played: number; peak: number };
    camera: {
      detached: boolean; preset: string; kind: string; position: [number, number, number]; yaw: number; pitch: number; roll?: number; fov: number; fov_set: boolean;
      easing: boolean; ease?: { type: string; progress: number }; instructions: number; presets: string[]; shakes: number;
      fade: { alpha: number; color: [number, number, number] }; target?: string; attached_to?: string; spline?: { name: string; seconds: number; total: number; points: number };
      aim_assist: Record<string, any> | null; aim_assist_registry: Record<string, any> | null; control_scheme: string; player_effects: boolean; listener: string; splines: number;
    };
    chunks: { loaded_columns: number; render_distance_blocks: number };
    data_screens: BedrockScreen[];
    data_store: Record<string, string | number | boolean>;
    dialog: BedrockDialog | null;
    /** How the last dialogs were answered or closed. */
    dialog_answers: Record<string, any>[];
    form: {
      id: number; type: string; title: string; content?: string; data: string; problem?: string; submit?: string; buttons?: { text: string; image?: { type: string; data: string } }[];
      elements?: { type: string; text?: string; value: unknown; options?: string[]; min?: number; max?: number; step?: number; placeholder?: string; tooltip?: string; button?: number }[];
    } | null;
    frame: number;
    hud: BedrockHud;
    inventory: {
      inventory: (BedrockItem | null)[]; armor: (BedrockItem | null)[]; offhand: BedrockItem | null; cursor: BedrockItem | null; held_slot: number;
      window: { id: number; type: string; title: string; position: [number, number, number]; slots: (BedrockItem | null)[]; data: Record<string, number>; [more: string]: any } | null;
      /** What the server answered to moved items. */
      requests: { request: number; ok: boolean; status: number; tick: number }[];
      cooldowns: Record<string, number>; bundles: number; lodestones: Record<string, any> | null;
    };
    /** The latest of each packet that only matters to a script, by its name, with the tick it came at. */
    latest: Record<string, Record<string, any>> | null;
    level_events: Record<string, any>[];
    maps: { id: string; filled: number; decorations: any[]; [more: string]: any }[];
    messages: { sequence: number; message: string; source: string; kind: string; tick: number }[] | null;
    npc: { name: string; text: string; scene: string; buttons: string[]; actions: { name: string; text?: string; mode: string; type: number }[]; npc: string } | null;
    packets: BedrockPackets;
    particles: ParticleFrame;
    player: Record<string, any>;
    players: { uuid: string; name: string; unique_id: string; platform: number; color: string; skin: { id: string; slim: boolean; cape: boolean; size?: [number, number]; geometry?: string; problem?: string }; [more: string]: any }[];
    /** What a pack or the server sent that this client could not show, and why. */
    problems: string[];
    /** How many entries each registry has: read them with bedrockRegistry. */
    registry: Record<string, any>;
    screens: string[];
    session: { dead: boolean; deaths: number; cause?: string; messages?: string[]; respawning: boolean; changing_dimension: boolean; latency_answers: number; transfer?: { address: string; port: number; followed: boolean } };
    settings_form: BedrockTopics['form'];
    shapes: { id: string; type: string; location: [number, number, number]; position?: [number, number, number]; scale: number; rotation: [number, number, number]; text?: string; seconds_left?: number; attached_to?: string; [more: string]: any }[];
    sign: { position: [number, number, number]; front: boolean } | null;
    sky: {
      time: number; time_of_day: number; day: number; daylight: number; rain: number; thunder: number; zenith_color: string; horizon_color: string;
      fog: { stack: string[] | null; using: string; near: number; far: number; known: string[] | null }; clocks: Record<string, any>;
      attribute_layers: any[] | null; attributes: Record<string, unknown>; graphics_overrides: any[]; texture_shifts: Record<string, any> | null;
    };
    sounds: {
      active: { name: string; position: [number, number, number]; volume: number; pitch: number; loops: number; playing: boolean; paused: boolean; handle?: string; seconds?: number; problem?: string; [more: string]: any }[];
      recent: { name: string; source: string; position: [number, number, number]; tick: number; played?: boolean; problem?: string; [more: string]: any }[];
      heard: Record<string, number> | null;
    };
    world: Record<string, any>;
  }

  /** What a Bedrock screenshot showed of each actor. */
  export interface ActorShot {
    runtime_id: number; type: string; pixels: number; model: boolean;
    bounds?: [number, number, number, number];
    landmarks?: Record<string, { x: number; y: number; visible: boolean; color: [number, number, number] }>;
  }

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
    /** Bits of ENTITY_TRAITS: what a player sees of it beyond its body. */
    traits: number;
    /** Bedrock only: the synced variant (minecraft:variant). */
    variant: number | null;
    /** Bedrock only: synced entity properties by name. */
    properties: Record<string, number | boolean | string> | null;
    /** Bedrock only: the client model resolved from resource packs, as of the last client tick. */
    model: BedrockModel | null;
    /** A tamed animal's owner (uuid). */
    owner: string | null;
    /** A villager's profession ('farmer', 'none', 'nitwit') and level. */
    profession: string | null;
    level: number;
    /** On an addEntity event: the packet's own number (a fishing bobber's or arrow's owner id). */
    data?: number;
    readonly baby: boolean;
    readonly sheared: boolean;
    readonly tame: boolean;
    /** A fishing bobber with a fish on it. */
    readonly biting: boolean;
    /** A zombie villager being cured. */
    readonly converting: boolean;
    aimPoint(): Vec3;
  }
  export const ENTITY_TRAITS: { baby: number; sheared: number; tame: number; biting: number; converting: number };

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
    /** The menu's numbers as the server sets them (containerSetData), by property. */
    data: Record<number, number>;
    /** A merchant menu's trades (merchantOffers). */
    offers: MerchantOffer[] | null;
    /** `data` by name for a furnace, brewing stand, enchanting table, anvil or beacon. */
    properties(): Record<string, number | number[]>;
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

  export interface MerchantOffer {
    costA: { item: string; count: number };
    costB: { item: string; count: number } | null;
    result: { item: string; count: number } | null;
    outOfStock: boolean;
    uses: number;
    maxUses: number;
    xp: number;
    specialPriceDiff: number;
    priceMultiplier: number;
    demand: number;
  }

  /** An advancement as the server reports it to this player. */
  export interface AdvancementProgress {
    id: string;
    parent: string | null;
    title: string | null;
    description?: string | null;
    requirements: string[][];
    /** criterion -> when it was done (ms since the epoch), or null. */
    criteria: Record<string, number | null>;
    done: boolean;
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
    auth?: 'offline' | 'microsoft';
    viewDistance?: number;
    /** The host the handshake names instead of the server's, for a proxy that reads a login ticket from it. */
    handshakeHost?: string;
    /** Bedrock: a folder or zip with the game's vanilla resource pack, instead of the one of --bedrock-assets. */
    bedrockAssets?: string;
  }

  export interface ClientEvents {
    init: () => void;
    login: () => void;
    spawn: () => void;
    tick: () => void;
    chat: (packet: ChatPacket) => void;
    death: (data: { message: string }) => void;
    /** On Bedrock also the name and number of the server's reason. */
    disconnect: (data: { reason: string; json: unknown; kicked: boolean; name?: string; code?: number }) => void;
    /** Bedrock: a form, dialogue, screen or sign opened (Client.dialog reads it); opened counts them. */
    bedrockDialog: (data: { screen: string; opened: number }) => void;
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
    /** UpdateAdvancements: the whole tree on joining (`reset`), then the advancements whose criteria changed. */
    updateAdvancements: (data: {
      reset: boolean;
      added: { id: string; parent: string | null; title: string | null; description: string | null; icon: string | null; frame: string | null; hidden: boolean; requirements: string[][] }[];
      removed: string[];
      progress: Record<string, Record<string, number | null>>;
    }) => void;
    /** An advancement was done (not sent for the ones done before joining). */
    advancement: (advancement: AdvancementProgress) => void;
    /** AwardStats (after requestStats): type is 'mined', 'crafted', 'used', 'broken', 'picked_up', 'dropped', 'killed', 'killed_by' or 'custom'. */
    awardStats: (data: { stats: { type: string; key: string; value: number }[] }) => void;
    merchantOffers: (data: { id: number; offers: MerchantOffer[]; level: number; xp: number; showProgress: boolean; canRestock: boolean }) => void;
    /** ContainerSetData: a menu's number (furnace progress, enchanting offers...). */
    containerSetData: (data: { id: number; property: number; value: number }) => void;
    [packet: string]: (...args: any[]) => void;
  }

  /** azalea's Client: one bot. */
  export interface ParticleFrame {
    frame: number;
    live: number;
    instances: number;
    dropped: number;
    emitters: Array<{
      id: number; effect: string; age: number; count: number;
      position: [number, number, number]; sample: Array<[number, number, number]>;
      /** The entity it follows. */
      actor?: number; emitting: boolean; loops: number; material: string; texture: string; facing: string; variables: Record<string, unknown>;
      /** The first few of its particles. */
      particles: Array<{
        position: [number, number, number]; velocity: [number, number, number]; age: number; lifetime?: number; rotation: number;
        size: [number, number]; color: [number, number, number, number]; uv: [number, number]; uv_size: [number, number]; touching: boolean;
      }>;
    }>;
    /** How many effects the packs have, and why each of the others cannot be read. */
    effects: number; broken: Record<string, string>;
  }

  export class Client extends EventEmitter {
    readonly edition: 'java' | 'bedrock';
    static join(options: JoinOptions): Client;
    on<K extends keyof ClientEvents>(name: K, listener: ClientEvents[K]): this;
    once<K extends keyof ClientEvents>(name: K, listener: ClientEvents[K]): this;
    off<K extends keyof ClientEvents>(name: K, listener: ClientEvents[K]): this;
    /** `dayTime` is the overworld's clock, wherever the bot is. */
    time: { gameTime: number; dayTime: number };
    commands: { rootIndex: number; entries: object[] } | null;
    bossBars: Map<string, { title: string; progress: number; color: string }>;
    teams: Map<string, { name: string; members: Set<string>; prefix?: string; suffix?: string }>;
    raining: boolean;
    /** A thunderstorm (the server's thunder level over a half). */
    thundering: boolean;
    /** Advancements as the server reported them, by id ('story/mine_stone'). */
    advancements: Map<string, AdvancementProgress>;
    /** Statistics the server sent: 'mined:stone' -> count. */
    stats: Map<string, number>;
    /** Asks for this player's statistics; resolves `stats` when they come, or null in time. */
    requestStats(timeoutMillis?: number): Promise<Map<string, number> | null>;
    /** The bed the bot sleeps in, or null. */
    sleepingPosition(): Vec3 | null;
    /** Whether it is burning (its entity's on-fire flag). */
    onFire(): boolean;
    /** Its mob effects: [name, amplifier, ticks left]. */
    effects(): readonly [string, number, number][];
    /** Blocks fallen since it last stood on something. */
    fallDistance(): number;
    /** The world scan into `out` (azaleajs:senses SCAN layout); params [radius, down, up, perClass, rays, darkRange].
     * Resolves how many values it wrote (0 before the class table is built). */
    scanInto(params: number[], out: Int32Array): number;
    leaveBed(): void;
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
    goto(goal: Goal, options?: { allowMining?: boolean; retryOnNoPath?: boolean }): Promise<{ reached: boolean; stalled?: boolean; position: Vec3 }>;
    startGoto(goal: Goal, options?: { allowMining?: boolean; retryOnNoPath?: boolean }): void;
    stopPathfinding(force?: boolean): void;
    pathfinderState(): { calculating: boolean; hasGoal: boolean; partial: boolean; path: [number, number, number][] };
    /** seconds: on Bedrock, how long it takes, where the client's guess (a bare hand) is wrong. */
    mine(position: Point, options?: { seconds?: number }): Promise<void>;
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
    /** A button of the open menu: an enchanting offer 0-2, a stonecutter or loom recipe, a lectern page. */
    containerButton(button: number): unknown;
    /** An offer of the open merchant menu, by its index. */
    selectTrade(index: number): void;
    /** The name an anvil gives the item in its first slot. */
    renameItem(name: string): void;
    /** The lines of a sign the bot just placed. */
    signUpdate(position: { x: number; y: number; z: number }, lines: string[], front?: boolean): void;
    /** Writes the book and quill in hotbar `slot`; signed with a title. */
    editBook(slot: number, pages: string[], title?: string | null): void;
    /** The biome at each position, or null where it is not loaded. */
    biomesAt(positions: { x: number; y: number; z: number }[]): (string | null)[];
    /** The biome at the bot's feet. */
    biome(): string | null;
    respawn(): void;
    disconnect(): void;
    waitTicks(ticks?: number): Promise<void>;
    /** overlay: false leaves the HUD and the open form out of a Bedrock picture. */
    screenshot(options?: { width?: number; height?: number; fov?: number; reach?: number; trace?: boolean; path?: string; overlay?: boolean }): { png: string; renderer?: string; path?: string; actors?: ActorShot[] };
    /** Bedrock only. Log every client tick to a .gob.gz movie trace that bedrock/client -movie replays. */
    traceStart(path: string): { path: string };
    traceStop(): { path: string; frames: number };
    /** Bedrock only. Read the most recent rendered player snapshot. It stays readable after the end, when `disconnect` says why. */
    bedrockState(): {
      particles: ParticleFrame; frame: number; screens: string[]; form: BedrockTopics['form'];
      hud: BedrockHud; chunks: { loaded_columns: number; render_distance_blocks: number };
      /** The software mixer: sounds playing now, sounds played since joining and the last tick's peak sample. */
      audio: { playing: string[]; played: number; peak: number };
      packets: BedrockPackets; asserts: BedrockAssert[]; session: BedrockTopics['session']; time: { time: number; rain: number; thunder: number };
      disconnect: { reason: string; code: number; message: string; filtered_message?: string; screen_hidden?: boolean } | null;
    };
    /** Bedrock only. These parts of what the player knows, as of now. */
    bedrockState<K extends keyof BedrockTopics>(topics: K | readonly K[]): Pick<BedrockTopics, K>;
    /** Bedrock only. What the server registered: names, or one entry in full (null when there is none). */
    bedrockRegistry(kind: 'blocks' | 'items' | 'biomes' | 'dimensions' | 'entities' | 'commands' | 'recipes' | 'trims' | 'rules' | 'shapes' | 'packets', name?: string): any;
    /** Bedrock only. Everything known of an entity, or of this player. */
    bedrockEntity(entity?: Entity | number): BedrockEntity | null;
    /** Bedrock only. Everything known of a block: state, boxes, light, block entity, a custom block's components. */
    bedrockBlock(position: Point): Record<string, any> | null;
    /** Bedrock only. Signs, chests, banners and the like near the player, nearest first. */
    blockEntities(options?: { kind?: string; radius?: number; limit?: number }): { position: [number, number, number]; id: string; data: any; sign?: { front: string; back: string; waxed: boolean }; open?: number }[];
    /** Bedrock only. The form, NPC dialogue, data driven screen, sign or death screen in front, or null. */
    dialog(): BedrockDialog | null;
    /**
     * Bedrock only. Presses a button (number or label; true or false for a question) after setting inputs by key or label.
     * A data driven screen also takes values alone. Throws for what a client would not let the player do: a control that
     * is disabled or not visible, a number out of range, an item that is not there.
     */
    answerDialog(answer?: { button?: number | string | boolean | null; values?: Record<string, unknown> }): { kind: string; did: string; [more: string]: any };
    /** Bedrock only. Closes it as Escape does, or answers a form as a busy player. Null when nothing was open. */
    closeDialog(options?: { busy?: boolean }): { kind: string; did: string } | null;
    /**
     * Bedrock only, as are the next three, and only with bedrockAssets: what shows on the screen in front, or on the HUD,
     * and where, as the client lays out its UI files and those of the server's packs.
     */
    screenLayout(options?: { name?: string }): BedrockLayout;
    /** Moves the mouse to a place of the layout. */
    pointAt(x: number, y: number): BedrockPointed;
    /** Clicks there; text is typed into a field. Throws for what the client would not let the player use. */
    clickAt(x: number, y: number, options?: { button?: 'left' | 'right'; shift?: boolean; text?: string }): BedrockPointed & { did: any };
    /** Turns the mouse wheel there, down when by is positive. */
    scrollAt(x: number, y: number, by: number): BedrockPointed & { scrolled: boolean };
    /** Bedrock only. Changes variables of the data store behind a data driven screen by their full names, unchecked. */
    setData(values: Record<string, string | number | boolean>): void;
    /** Bedrock only. Moves a stack, or part of it, between slots. */
    moveItem(from: BedrockSlot, to: BedrockSlot, count?: number): { request: number; moved: number; swapped: boolean };
    /** Bedrock only. What the middle mouse button does. */
    pickBlock(position: Point, withData?: boolean): void;
    pickEntity(entity: Entity | number, withData?: boolean): boolean;
    /** Bedrock only. */
    dismount(): void;
    openInventory(): void;
    openSettings(): void;
    /** Bedrock only. The held map or the one with this id; known is false until the server sent it. */
    readMap(options?: { id?: string | number; path?: string }): { id: string; known: boolean; path?: string; [more: string]: any };
    bedrockInput(input: Record<string, unknown>): unknown;
    /** Bedrock: records the view to a video; with audio (the default) the sounds played while recording become its sound track. */
    recordStart(path: string, fps?: number, audio?: boolean): unknown;
    /** audio_seconds is set when a sound track was added. */
    recordStop(): { path: string; frames: number; dropped: number; audio_seconds?: number };
  }
  export default Client;
}

declare module 'azaleajs:runtime' {
  export function op(botId: number, name: string, args?: object): any;
  export function opAsync(botId: number, name: string, args?: object): Promise<any>;
  export function sleep(millis: number): Promise<void>;
  /** A timeout on the wall clock whatever the run (in a sprinted run `setTimeout` and `sleep` are virtual time). */
  export function wallTimeout(fn: (...args: any[]) => void, millis: number, ...args: any[]): { id: number };
  export function wallSleep(millis: number): Promise<void>;
  /** Milliseconds on the machine's clock whatever the run: for measuring, never for behaviour. */
  export function machineNow(): number;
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
    constructor(options: { name: string; host?: string; port?: number; random?: () => number });
    name: string;
    /** The bot's random source: its own seeded stream under --seed (azaleajs:random), else Math.random. */
    random: () => number;
    /** The azalea client, for anything the verbs leave out. */
    client: Client;
    chat: { at: number; position: string; text: string }[];
    ended: boolean;
    endReason: string | null;
    /** The last death message vanilla sent ("<name> was blown up by Creeper"). */
    lastDeathMessage?: string;
    /** When set, a search that finds no path at all ends the walk ('no path'), and a goal that ended 'no path' or
     * 'stalled' is not walked to again from about there for `unreachableMillis` (60 s). */
    noPathMillis?: number | null;
    unreachableMillis?: number;
    /** Whether a walk to this goal (goalKey) failed lately from about here. */
    knownUnreachable(key: string): boolean;
    rememberUnreachable(key: string): void;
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
  /** A goal as a short key, its numbers to whole blocks. */
  export function goalKey(goal: import('azaleajs:client').Goal): string;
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
  /** A remembered entity: a view of a slot of the bounded entity memory (the same object for the slot's life). */
  export interface Memory {
    readonly id: number;
    entity: Entity | null;
    name: string;
    kind: 'player' | 'hostile' | 'item' | 'npc' | 'animal' | 'other';
    /** Its class record (azaleajs:classes) and what it says. */
    readonly record: number;
    readonly class: string;
    readonly tier: number;
    has(flag: 'ranged' | 'explodes' | 'flies' | 'swims' | 'undead' | 'lookProvoked' | 'breeds' | 'trades'): boolean;
    position: Vec3;
    seenAt: number;
    hurtAt: number;
    hurtMe: number;
    gone: boolean;
    searched: boolean;
    visible: boolean;
    /** A neutral mob or player that turned on this bot. */
    provoked: boolean;
    distance: number;
    danger: number;
  }
  export class EntityMemory {
    constructor(capacity?: number);
    readonly capacity: number;
    size: number;
    readonly bytes: number;
    get(id: number): Memory | undefined;
    has(id: number): boolean;
    values(): Memory[];
    delete(id: number): void;
    clear(): void;
    claim(id: number, record: number, now: number, here: Vec3, x: number, y: number, z: number): number;
    setPosition(slot: number, x: number, y: number, z: number): void;
  }
  export interface Place {
    x: number;
    y: number;
    z: number;
    tier: number;
    distance: number;
    seenAt?: number;
  }
  /** The best K spots of each block class seen. */
  export class PlaceMemory {
    constructor(perClass?: number, classes?: string[]);
    readonly perClass: number;
    readonly bytes: number;
    readonly size: number;
    note(classIndex: number, tier: number, x: number, y: number, z: number, here: Vec3, now: number): boolean;
    nearest(className: string, from: Vec3, options?: { minTier?: number; maxTier?: number; accept?: (x: number, y: number, z: number) => boolean }): Place | null;
    list(className: string, from: Vec3): Place[];
    forget(x: number, y: number, z: number): void;
    clear(): void;
  }
  export const SCAN: Record<'COUNTS' | 'LIGHT_BLOCK' | 'SKY' | 'DROP' | 'HAZARDS' | 'EDGES' | 'DEEPEST' | 'HAZARD' | 'WATER_DEPTH' | 'READ' | 'TOP_COUNT' | 'TOP', number>;
  export const HAZARD: Record<'LAVA_NEAR' | 'LAVA_CLOSE' | 'FIRE' | 'EYES_IN_WATER' | 'POWDER_SNOW' | 'PRICKLY' | 'MAGMA' | 'SUFFOCATING' | 'FEET_IN_WATER' | 'LAVA_BELOW', number>;
  export const SOUND_KINDS: string[];
  export function soundKind(name: string): number;
  export interface Heard {
    kind: string;
    at: number;
    record: number;
    position: Vec3;
  }
  export interface Perception {
    at: number;
    position: Vec3;
    health: number;
    healthFraction: number;
    food: number;
    saturation: number;
    air: number;
    onFire: boolean;
    effects: readonly [string, number, number][];
    fallDistance: number;
    falling: boolean;
    inWater: boolean;
    inLava: boolean;
    onGround: boolean;
    velocityY: number;
    isDay: boolean;
    dayTime: number;
    raining: boolean;
    thundering: boolean;
    dimension: string | null;
    bossBars: number;
    hurtRecently: boolean;
    hurtAt: number;
    /** The world scan: hazard bits (HAZARD), edge bits, the drop under the feet and the deepest beside it, water depth,
     * open sky, light (block, sky, the brighter), the nearest hazard, per-class counts (the scan buffer). */
    scanned: boolean;
    hazards: number;
    edges: number;
    drop: number;
    deepestDrop: number;
    waterDepth: number;
    sky: boolean;
    blockLight: number;
    skyLight: number;
    light: number;
    eyesInWater: boolean;
    nearestHazard: { tier: number; x: number; y: number; z: number };
    counts: Int32Array | null;
    places: PlaceMemory;
    foodItem: ItemStack | null;
    freeSlots: number;
    held: ItemStack | null;
    heldWear: number;
    xpLevel: number;
    seen: Memory[];
    friends: Memory[];
    strangers: Memory[];
    hostiles: Memory[];
    npcs: Memory[];
    drops: Memory[];
    animals: Memory[];
    projectiles: Memory[];
    threats: Memory[];
    threat: Memory | null;
    threatDistance: number;
    attacker: Memory | null;
    /** A projectile in flight on course to hit it. */
    incoming: Memory | null;
    /** The nearest entity that explodes, within 16. */
    explosive: Memory | null;
    /** A fuse heard in the last 2.5 s. */
    fuse: Heard | null;
    disturbance: { kind: string; position: Vec3; at: number; source: string; checked: boolean } | null;
    mention: { at: number; text: string; speaker: string; answered: boolean } | null;
  }
  export class Senses {
    memory: EntityMemory;
    places: PlaceMemory;
    readonly bytes: number;
    scans: number;
    scansSkipped: number;
    configure(options: object): void;
    perceive(friends?: Set<string>): Perception;
    refreshBody(perception: Perception): void;
    heard(kind: string, millis?: number): Heard | null;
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

  export const TRAITS: ['aggression', 'courage', 'curiosity', 'sociability', 'greed', 'patience', 'skill'];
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
    /** Its reflexes: reaction ids, classes or { reaction, options } (azaleajs:reactions). */
    static reactions: (string | typeof import('azaleajs:reactions').Reaction | { reaction: string | typeof import('azaleajs:reactions').Reaction; options?: Record<string, any> })[];
    /** The weighted goals it gives its Pursuit behaviour (azaleajs:pursuit). */
    static goals: import('azaleajs:pursuit').GoalEntry[] | null;
    reflexes: import('azaleajs:reactions').Reflexes | null;
    /** A reflex wants the bot now: the think loop stops waiting. */
    wake(): void;
    /** The stuck detector (`stuckMillis`, `stuckBlocks`): counts `stuck.<state>` and asks the behaviour to let go. */
    watchProgress(perception: import('azaleajs:senses').Perception): void;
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
    /** The run's report only: a key of its own in the written report, replaced when set again. */
    section?(name: string, value: unknown): void;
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
    /** Join in steps: 'BOTS:EVERY' ('25:2m'), or with how long the full crowd plays once the last bot started joining (`hold`, one step if left out). With a ramp, `duration` limits the whole run. */
    ramp?: string | { bots: number; every: string | number; hold?: string | number };
    /** Where the bots go when the command line names no server. */
    server?: string;
    /** The bots are <namePrefix><index> (default bot_). */
    namePrefix?: string;
    /** Run the archetypes' load flavour (`loadDefaults`). */
    load?: boolean;
    /** Tick as fast as a lockstep server lets the bots (`--sprint`): every time in the run is virtual, 50 ms a game tick. */
    sprint?: boolean;
    bots: { archetype: string | typeof Archetype; count?: number; options?: Record<string, any> }[];
    allow?: string[];
    checks?: Check[];
    after?(report: Report, bots: { name: string; archetype: string; joined: boolean; actions: number; errors: number; ended: string }[]): Promise<void> | void;
  }
  /** A scenario run from a script: joins its bots one after another, plays, stops, checks; start() resolves whether it passed. */
  export class Run {
    constructor(scenario: Scenario, settings?: { server?: string; duration?: string | number; joinEvery?: string | number });
    scenario: Scenario;
    name: string;
    report: Report;
    allow: string[];
    durationMillis: number;
    joinEveryMillis: number;
    stopping: boolean;
    botNames: string[];
    /** The Run's server (else null: the command line's). */
    host: string | null;
    port: number | null;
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
  import { Brain } from 'azaleajs:brain';
  export * from 'azaleajs:archetype';
  export * from 'azaleajs:brain';
  export * from 'azaleajs:mix';
  export { Senses, EntityMemory, PlaceMemory } from 'azaleajs:senses';
  export { Reaction, Reflexes } from 'azaleajs:reactions';
  export { Goal } from 'azaleajs:goals';
  export { Pursuit } from 'azaleajs:pursuit';
  export { classes } from 'azaleajs:classes';
  export { Player, BOT_PROTOCOL, anyLineIncludes, sleep, toVec3, itemLabel, itemLore, textOf } from 'azaleajs:player';
  export { Report } from 'azaleajs:report';
  export { Run, parseDuration, resolveArchetype, parseMix, pickFromMix, botName } from 'azaleajs:run';
  export { CHAT_CHECKS } from 'azaleajs:checks';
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
  export class Survival extends Brain {}
  export class Drifter extends PremadeBase {}
}

declare module 'azaleajs:skills' {
  import { Player } from 'azaleajs:player';
  import { BlockState } from 'azaleajs:block';
  import { Recipe } from 'azaleajs:registry';
  import { Vec3 } from 'azaleajs:vec3';

  export type Position = Vec3 | { x: number; y: number; z: number };
  /** Every skill resolves `ok`, and `reason` when it did not manage. */
  export interface SkillResult {
    ok: boolean;
    reason?: string;
  }
  /** What is short: so many of any of `items`. */
  export type Missing = { items: string[]; count: number }[];

  /** Crafts with clicks in the 2x2 grid or on a crafting table (the nearest, else one placed from the inventory). */
  export function craft(
    player: Player,
    item: string,
    count?: number,
    options?: { table?: Position; maxDistance?: number; place?: boolean; recipe?: string; avoid?: Set<string> | null },
  ): Promise<SkillResult & { made: number; recipe?: string; missing?: Missing; table?: Vec3 | null; placed?: boolean }>;
  export function planCraft(recipe: Recipe, have: Map<string, number>, times: number, width: number): { slot: number; kind: string }[] | null;
  export function chooseRecipes(item: string, have: Map<string, number>): Recipe[];
  export function missingFor(recipe: Recipe, have: Map<string, number>, times: number): Missing;
  export function recipeCells(recipe: Recipe, width: number): { slot: number; items: string[] }[] | null;

  /** Smelts in a furnace (blast furnace, smoker): input, fuel, the output shift-clicked out as it cooks. */
  export function smelt(
    player: Player,
    item: string,
    count?: number,
    options?: { input?: string; fuel?: string; furnace?: Position; station?: 'furnace' | 'blast_furnace' | 'smoker'; maxDistance?: number; place?: boolean; wait?: boolean; avoid?: Set<string> | null },
  ): Promise<SkillResult & { made: number; cooking?: number; furnace?: Vec3; recipe?: string; missing?: Missing; station?: Vec3 }>;
  export function takeOutput(player: Player, position: Position): Promise<SkillResult & { taken: number; item?: string | null }>;
  export function fuels(): [string, number][];
  export function chooseCooking(item: string, have: Map<string, number>, station?: string | null): { recipe: Recipe; input: string | null } | null;

  /** The best tool carried for the block (correct for its drops first, then fastest), or null for the hand. */
  export function bestToolFor(player: Player, block: string | BlockState, have?: Map<string, number> | null): { item: string; correct: boolean; ticks: number | null } | null;
  export function canHarvest(player: Player, block: string | BlockState, have?: Map<string, number> | null): boolean;
  /** The weakest tools that harvest the block; [] when it needs none. */
  export function toolsNeededFor(block: string | BlockState): string[];
  export function equipBestTool(player: Player, block: string | BlockState): Promise<{ item: string; correct: boolean; ticks: number | null } | null>;

  /** Mines blocks (names or '#block_tag's) and picks up the drops until `count` more are carried. */
  export function mineAndCollect(
    player: Player,
    kinds: string | string[],
    count?: number,
    options?: { item?: string; maxDistance?: number; timeoutMillis?: number; collect?: boolean; exposedOnly?: boolean; allowMining?: boolean; approachMillis?: number; maxUnreached?: number; stopping?: () => boolean },
  ): Promise<SkillResult & { gained: number; mined: number; tools?: string[]; buried?: number; unreached?: number }>;
  export function collectDrops(player: Player, around: Vec3, options?: { radius?: number; timeoutMillis?: number }): Promise<number>;

  /** Runs a mob down (steering by hand when close and level, the path finder otherwise) and hits it with the swing
   * charged until it dies, gets `giveUpDistance` away or `timeoutMillis` passes. */
  export function chase(
    player: Player,
    target: import('azaleajs:client').Entity,
    options?: { timeoutMillis?: number; giveUpDistance?: number; stuckMillis?: number; stopping?: () => boolean },
  ): Promise<SkillResult & { hits: number; position: Vec3 }>;
  /** The mob to go for: the nearest calm one on its level among those `accepts` takes. */
  export function pickPrey(player: Player, accepts: (entity: import('azaleajs:client').Entity) => boolean, maxDistance?: number): import('azaleajs:client').Entity | null;
  /** A swing's charge time with the held item, in milliseconds. */
  export function swingMillis(held: string | null): number;

  export type ItemsWanted = Record<string, number> | string[] | ((item: import('azaleajs:item').ItemStack) => boolean);
  export function store(player: Player, position: Position, items: ItemsWanted): Promise<SkillResult & { moved: Record<string, number>; short?: Record<string, number> }>;
  export function withdraw(player: Player, position: Position, items: ItemsWanted): Promise<SkillResult & { moved: Record<string, number>; short?: Record<string, number> }>;
  export function contents(player: Player, position: Position): Promise<Record<string, number> | null>;

  /** Sleeps in the nearest bed (or `bed`), waits up to `waitMillis` for the morning, gets up. */
  export function sleep(player: Player, options?: { bed?: Position; maxDistance?: number; waitMillis?: number }): Promise<SkillResult & { morning: boolean; bed: Vec3 | null }>;

  export function counts(player: Player): Map<string, number>;
  export function countOf(player: Player, kind: string): number;
  export function approach(player: Player, position: Position, timeoutMillis?: number, options?: { allowMining?: boolean }): Promise<boolean>;
  /** Which positions have a face open to the air, from one engine call. */
  export function exposed(player: Player, positions: Position[]): boolean[];
  /** Whether a block cell overlaps the player's body. */
  export function overlapsBody(player: Player, spot: Position): boolean;
  /** Whether a right click on the block does something of its own (a table opens), so nothing is placed against it. */
  export function clickable(block: BlockState | null): boolean;

  export interface DigResult extends SkillResult {
    dug: number;
    steps: number;
    hazard?: string | null;
  }
  export interface DigOptions {
    toY?: number;
    steps?: number;
    length?: number;
    dx?: number;
    dz?: number;
    until?: () => boolean;
    stopping?: () => boolean;
    /** Dig blocks that want a tool it lacks all the same (slowly, nothing dropped). */
    force?: boolean;
    /** Stop ('opening', with the `cell`) where the way ahead is open already (a cave). */
    closed?: boolean;
  }
  /** A staircase down to `toY` (never straight down), lava and water beside the next block ending that way. */
  export function digStairs(player: Player, options?: DigOptions): Promise<DigResult>;
  /** A staircase up to `toY`. */
  export function digUp(player: Player, options?: DigOptions): Promise<DigResult>;
  /** A tunnel two high, `length` on. */
  export function tunnel(player: Player, options?: DigOptions): Promise<DigResult>;
  /** Places a building block (or `kind`) at `target` against a solid neighbour. */
  export function placeAt(player: Player, target: Position, options?: { kind?: string | null; replaceLiquid?: boolean }): Promise<SkillResult & { already?: boolean }>;
  export function buildingBlocks(player: Player): number;
  export const BUILDING_BLOCKS: string[];
  export function stationNear(player: Player, kind: string, options?: { at?: Position | null; maxDistance?: number; place?: boolean; avoid?: Set<string> | null }): Promise<Vec3 | null>;
  export function placeFromInventory(player: Player, kind: string): Promise<Vec3 | null>;

  type Entity = import('azaleajs:client').Entity;
  /** Puts `item` in the hand; null: an empty hand where the hotbar has a free slot. */
  export function hold(player: Player, item: string | null): Promise<boolean>;
  /** Right-clicks a block holding `item` (walking into reach); `expect` says it worked, on `watch` when given. */
  export function useOnBlock(
    player: Player,
    position: Position,
    item: string | null,
    options?: { face?: string; expect?: ((block: BlockState) => boolean) | null; watch?: Position | null; timeoutMillis?: number; ticks?: number },
  ): Promise<SkillResult & { block?: BlockState | null }>;
  /** Right-clicks an entity holding `item` (walking up to it). */
  export function useOnEntity(
    player: Player,
    entity: Entity,
    item: string | null,
    options?: { expect?: ((entity: Entity | null) => boolean) | null; timeoutMillis?: number; ticks?: number },
  ): Promise<SkillResult>;
  /** Fills a bucket or bottle from the nearest source of `liquid`. */
  export function fillFrom(player: Player, liquid: string, item?: string, options?: { maxDistance?: number; timeoutMillis?: number }): Promise<SkillResult & { made: string | null }>;
  export function pour(player: Player, position: Position, item?: string, options?: { face?: string }): Promise<SkillResult>;
  export function liquidSource(player: Player, liquid: string, maxDistance?: number): Vec3 | null;

  /** Farming: tilling, planting, harvesting (and replanting), bone meal; crops by block, seeds by a table. */
  export function till(player: Player, position: Position, hoe?: string | null): Promise<SkillResult & { already?: boolean }>;
  export function plant(player: Player, position: Position, seed: string): Promise<SkillResult & { already?: boolean }>;
  export function harvest(player: Player, position: Position, options?: { replant?: boolean }): Promise<SkillResult & { replanted?: boolean }>;
  export function boneMeal(player: Player, position: Position): Promise<SkillResult>;
  export function mature(block: BlockState | { kind: string; properties?: Record<string, string> } | null): boolean;
  export function cropOf(seed: string): string | null;
  export function cropsFor(item: string): string[];
  export function maxAge(kind: string): number;
  export function farmSpots(player: Player, water: Position, count?: number): Vec3[];
  export function bestHoe(player: Player): string | null;
  export function tillable(block: BlockState | null): boolean;
  export const SEEDS: Record<string, { seed: string; product: string }>;

  /** Fishing: casts, waits for the bite, reels in, until `catches` came in. */
  export function fish(
    player: Player,
    options?: { catches?: number; timeoutMillis?: number; biteMillis?: number; stopping?: () => boolean; rod?: string },
  ): Promise<SkillResult & { caught: Record<string, number>; casts: number; missing?: Missing }>;
  export function fishingSpot(player: Player, maxDistance?: number): { water: Vec3; stand: Vec3 } | null;

  /** Animals: breeding a pair, taming, shearing, milking. */
  export function breed(player: Player, kind: string, options?: { maxDistance?: number; stopping?: () => boolean }): Promise<SkillResult & { baby?: number; missing?: Missing }>;
  export function breedFood(kind: string): string[];
  export function tame(player: Player, animal: Entity, options?: { stopping?: () => boolean }): Promise<SkillResult & { missing?: Missing }>;
  export function tamingOf(kind: string): { feed?: string[]; ride?: true } | null;
  export function needsTaming(kind: string): boolean;
  export function shear(player: Player, sheep: Entity): Promise<SkillResult & { missing?: Missing }>;
  export function milk(player: Player, animal: Entity): Promise<SkillResult & { missing?: Missing }>;
  export function adults(player: Player, kind: string, options?: { maxDistance?: number; tamed?: boolean | null }): Entity[];
  export const TAMING: Record<string, { feed?: string[] | string; ride?: true }>;

  /** A merchant's offer, as the merchantOffers event gives it. */
  export interface Offer {
    costA: { item: string; count: number };
    costB: { item: string; count: number } | null;
    result: { item: string; count: number } | null;
    outOfStock: boolean;
    uses?: number;
    maxUses?: number;
    specialPriceDiff?: number;
    priceMultiplier?: number;
    demand?: number;
  }
  export function openTrades(player: Player, merchant: Entity, options?: { timeoutMillis?: number }): Promise<SkillResult & { offers?: Offer[]; menu?: unknown }>;
  export function trade(player: Player, merchant: Entity, pick: number | ((offer: Offer) => boolean), options?: { times?: number }): Promise<SkillResult & { made: number; got: Record<string, number>; offer?: Offer; offers?: Offer[] }>;
  export function priceOf(offer: Offer): number;
  export function canAfford(player: Player, offer: Offer, times?: number): boolean;

  /** The enchanting table, anvil, grindstone, brewing stand and smithing table. */
  export function enchant(player: Player, item: string, options?: { slot?: number; at?: Position; maxDistance?: number }): Promise<SkillResult & { offer?: { slot: number; cost: number }; costs?: number[] }>;
  export function anvil(player: Player, item: string, options?: { with?: string; withCount?: number; name?: string; at?: Position }): Promise<SkillResult & { cost?: number }>;
  export function grindstone(player: Player, item: string, options?: { with?: string; at?: Position }): Promise<SkillResult>;
  export function brew(player: Player, ingredient: string, options?: { bottles?: string; at?: Position }): Promise<SkillResult & { brewed?: number; missing?: Missing }>;
  export function smith(player: Player, template: string, base: string, addition: string, options?: { at?: Position }): Promise<SkillResult & { missing?: Missing }>;

  /** A container's worth to a player, and taking what is worth `minWorth` or more. */
  export function worthOf(kind: string): number;
  export function loot(player: Player, position: Position, options?: { minWorth?: number }): Promise<SkillResult & { moved: Record<string, number>; seen: Record<string, number> }>;

  /** A base's fixtures: put down, a sign or book written, a block pressed, a vehicle ridden. */
  export function putDown(player: Player, kind: string): Promise<Vec3 | null>;
  export function writeSign(player: Player, kind: string, lines: string[]): Promise<SkillResult & { position?: Vec3 }>;
  export function writeBook(player: Player, pages: string[], title?: string | null): Promise<SkillResult>;
  export function pressBlock(player: Player, position: Position): Promise<SkillResult>;
  export function ride(player: Player, item: string, options?: { maxDistance?: number }): Promise<SkillResult & { vehicle?: Entity }>;
  export function dismount(player: Player, vehicle?: Entity | null, options?: { collect?: boolean }): Promise<SkillResult>;
  export function openSpot(player: Player, distance?: number): Vec3 | null;
}

declare module 'azaleajs:skills/craft' {
  export { craft, planCraft, chooseRecipes, missingFor, recipeCells } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/smelt' {
  export { smelt, takeOutput, fuels, chooseCooking } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/tools' {
  export { bestToolFor, canHarvest, toolsNeededFor, equipBestTool } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/mine' {
  export { mineAndCollect, collectDrops } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/chest' {
  export { store, withdraw, contents, loot, worthOf } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/use' {
  export { hold, useOnBlock, useOnEntity, fillFrom, pour, liquidSource } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/farm' {
  export { till, plant, harvest, boneMeal, mature, cropOf, cropsFor, maxAge, farmSpots, bestHoe, tillable, SEEDS } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/fish' {
  export { fish, fishingSpot } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/animals' {
  export { breed, breedFood, tame, tamingOf, needsTaming, shear, milk, adults, TAMING } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/trade' {
  export { openTrades, trade, priceOf, canAfford } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/stations' {
  export { enchant, anvil, grindstone, brew, smith } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/place' {
  export { putDown, writeSign, writeBook, pressBlock, ride, dismount, openSpot } from 'azaleajs:skills';
}
declare module 'azaleajs:landmarks' {
  import { Vec3 } from 'azaleajs:vec3';
  export interface Landmark {
    kind: string;
    structure: string;
    position: { x: number; y: number; z: number };
    containers: { x: number; y: number; z: number; looted: boolean }[];
    at: number;
  }
  export interface Signature {
    structure: string;
    all?: string[];
    any?: string[];
    with?: string[];
    mobs?: string[];
    count?: number;
    biomes?: RegExp;
    variant?: (biome: string) => string;
  }
  /** What structures are recognised by (their template blocks, their dwellers, the biome for the variant). */
  export const SIGNATURES: Signature[];
  /** The landmarks seen from here that it did not know: remembered, counted, returned. */
  export function recognise(ctx: import('azaleajs:goals').GoalContext): Landmark[];
  export function lootable(ctx: import('azaleajs:goals').GoalContext): { landmark: Landmark; container: Landmark['containers'][number] } | null;
  export function biomeHere(player: import('azaleajs:player').Player): string | null;
  export type { Vec3 };
}
declare module 'azaleajs:skills/sleep' {
  export { sleep } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/dig' {
  export { digStairs, digUp, tunnel } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/build' {
  export { placeAt, buildingBlocks, BUILDING_BLOCKS } from 'azaleajs:skills';
}
declare module 'azaleajs:skills/combat' {
  export { chase, pickPrey, swingMillis } from 'azaleajs:skills';
}

declare module 'azaleajs:classes' {
  /** Class, tier and flag names per kind. */
  export const KINDS: Record<'entity' | 'block' | 'item', { classes: string[]; flags: string[]; tagRegistry: string }>;
  export const CLASS: Record<'entity' | 'block' | 'item', Record<string, number>>;
  export const FLAG: Record<'entity' | 'block' | 'item', Record<string, number>>;
  export const TOOL_TIER_SHIFT: number;
  export function pack(classIndex: number, tier: number, flagBits: number): number;
  export function classOf(record: number): number;
  export function tierOf(record: number): number;
  export function toolTierOf(record: number): number;
  export interface Described {
    class: string;
    tier: number;
    flags: string[];
    toolTier?: number;
  }
  export function describe(kind: 'entity' | 'block' | 'item', record: number): Described;
  /** A class rule: matched by names, tiers, category, tag, pattern or match (all given must hold). */
  export interface ClassRule {
    id: string;
    kind: 'entity' | 'block' | 'item';
    names?: string[];
    tiers?: Record<string, number>;
    category?: string | string[];
    tag?: string | string[];
    pattern?: RegExp | string;
    match?: (entry: { kind: string; name: string; id: number; category?: string; tags: (name: string) => boolean; [key: string]: any }) => boolean;
    class?: string;
    tier?: number | ((entry: any) => number);
    flags?: string[];
    toolTier?: number;
    before?: string;
  }
  export function mergeRules(list: ClassRule[], incoming: ClassRule[]): ClassRule[];
  export function loadRules(): Promise<ClassRule[]>;
  export function buildKind(kind: 'entity' | 'block' | 'item', rules: ClassRule[]): { records: Uint16Array; unclassified: string[]; ruleOf: Map<string, string> };
  export interface ClassTable {
    generation: number;
    unclassified: Record<string, string[]> | null;
    record(kind: 'entity' | 'block' | 'item', name: string): number;
    entityRecord(name: string): number;
    blockRecord(name: string): number;
    itemRecord(name: string): number;
    entity(name: string): Described;
    block(name: string): Described;
    item(name: string): Described;
    members(kind: 'entity' | 'block' | 'item', className: string, tier?: number | [number, number] | null): string[];
  }
  export function classes(): Promise<ClassTable>;
  export function rebuild(rules?: ClassRule[] | null): Promise<ClassTable>;
  export function classesNow(): ClassTable | null;
  export function forgetClasses(): void;
}

declare module 'azaleajs:tactics' {
  import { Player } from 'azaleajs:player';
  import { Entity } from 'azaleajs:client';
  export function recordOf(entity: Entity): number;
  export function hasFlag(entity: Entity, flag: string): boolean;
  export function gearTier(player: Player): number;
  export function fightable(entity: Entity, gear: number, options?: { explosive?: boolean }): boolean;
  export function inClass(entity: Entity, filter: { class?: string; tier?: number | [number, number] | null; flags?: string[]; without?: string[] }): boolean;
}

declare module 'azaleajs:reactions' {
  import { Archetype } from 'azaleajs:archetype';
  import { Perception } from 'azaleajs:senses';
  import { Player } from 'azaleajs:player';
  import { Client } from 'azaleajs:client';
  import { Point } from 'azaleajs:player';
  export interface ReactionContext {
    archetype: Archetype;
    player: Player;
    client: Client;
    perception: Perception;
    event: { name: string; data: any } | null;
    reaction: Reaction;
    readonly stopping: boolean;
    perceive(): Perception;
    count(name: string): void;
  }
  /** A reflex: how urgent now (0 to 1) from a perception or an event, and one short thing to do. */
  export class Reaction {
    static id: string;
    static description: string;
    static defaults: Record<string, any>;
    static events: string[];
    constructor(archetype: Archetype, options?: Record<string, any>);
    archetype: Archetype;
    options: Record<string, any>;
    firedAt: number;
    readonly id: string;
    readonly player: Player;
    readonly client: Client;
    trigger(perception: Perception, event: { name: string; data: any } | null): number;
    armed(perception: Perception): boolean;
    run(ctx: ReactionContext): Promise<void>;
  }
  export function reactionDelay(skill: number, random?: () => number): number;
  export function missChance(skill: number): number;
  export function headingTo(from: Point, to: Point): number;
  export function runFrom(player: Player, point: Point, millis: number, sprint?: boolean): Promise<void>;
  export class Reflexes {
    constructor(archetype: Archetype, entries: any[]);
    reactions: Reaction[];
    pending: { reaction: Reaction; urgency: number; dueAt: number } | null;
    fired: number;
    setup(): Promise<void>;
    check(perception: Perception, event: { name: string; data: any } | null): object | null;
    due(): object | null;
    untilDue(): number;
    runPending(): Promise<void>;
    detach(): void;
  }
}

declare module 'azaleajs:obtain' {
  export interface PlanNode {
    item: string;
    count: number;
    how: 'have' | 'craft' | 'smelt' | 'mine' | 'hunt' | 'withdraw' | 'harvest' | 'fish' | 'use' | 'set' | 'fill' | 'wait' | 'trade' | 'weather' | 'none';
    cost: number;
    children: PlanNode[];
    recipe?: string;
    station?: string;
    times?: number;
    block?: string;
    blocks?: string[];
    tool?: string | null;
    mob?: string;
    mobs?: string[];
    kills?: number;
    chest?: { x: number; y: number; z: number };
    reason?: string;
    /** A use step's item used ('#axes': any axe), what the block becomes, the block properties it must have, the block
     * it puts down first; a fill step's liquid; a set or weather step's item it comes from and the stage; a trade's
     * merchant (entity id), offer index and where it was. */
    use?: string;
    becomes?: string | null;
    ready?: Record<string, string> | null;
    place?: string;
    liquid?: string;
    from?: string;
    stage?: number;
    merchant?: number;
    offer?: number;
    position?: { x: number; y: number; z: number };
  }
  export interface PlannerWorld {
    have: Map<string, number>;
    seen: (block: string) => boolean;
    chests: { position: { x: number; y: number; z: number }; items: Map<string, number> }[];
    failed: Map<string, number>;
    mobsSeen: Set<string>;
    maxDepth: number;
    stations: Record<string, unknown>;
    now: number;
    without: Set<string>;
    /** Down a mine: what is on the surface costs the walk. */
    underground: boolean;
    /** How many grown crops of a block it sees. */
    cropsReady: ((block: string) => number) | null;
    /** Trades it knows of. */
    offers: (import('azaleajs:skills').Offer & { merchant: number; index: number; position: { x: number; y: number; z: number } })[];
  }
  export function worldFor(input?: Partial<PlannerWorld>): PlannerWorld;
  /** What a plan burns: coal, charcoal, every kind of planks. */
  export function burnables(): string[];
  /** Each item's chance per catch on a rod. */
  export function fishingLoot(): Map<string, number>;
  /** What a weathered copper item weathers from, and its stage (1-3). */
  export function weatheringOf(item: string): { from: string; stage: number } | null;
  /** Whether a player hunts a mob for its drops (not a pet). */
  export function huntable(mob: string): boolean;
  /** The cheapest plan; with `limit` only one that costs less, else a node of no way. */
  export function planObtain(item: string, count: number, world: PlannerWorld, limit?: number): PlanNode;
  export function nextStep(node: PlanNode): PlanNode | null;
  export function describePlan(node: PlanNode): string[];
  export function isNatural(block: string): boolean;
  export function reachableItems(): Set<string>;
}

declare module 'azaleajs:goals' {
  import { Player } from 'azaleajs:player';
  import { Client } from 'azaleajs:client';
  import { Perception, Senses } from 'azaleajs:senses';
  import { Archetype } from 'azaleajs:archetype';
  import { Entity } from 'azaleajs:client';
  import { PlanNode, PlannerWorld } from 'azaleajs:obtain';
  export interface Progress {
    home: { x: number; y: number; z: number } | null;
    bed: { x: number; y: number; z: number } | null;
    shelter: { position: { x: number; y: number; z: number }; door: number[][]; bed: number[] } | null;
    stations: Record<string, { x: number; y: number; z: number }>;
    chests: { position: { x: number; y: number; z: number }; items?: Record<string, number> }[];
    done: Set<string>;
    failures: Map<string, number>;
    deaths: number;
    slept: number;
    log: string[];
    [key: string]: any;
  }
  export interface GoalContext {
    archetype: Archetype;
    readonly brain: Archetype | null;
    readonly player: Player;
    readonly client: Client;
    readonly senses: Senses;
    readonly perception: Perception;
    readonly stopping: boolean;
    readonly progress: Progress;
    readonly options: Record<string, any>;
    without: Set<string> | null;
    current: string | null;
    count(name: string): void;
    log(line: string): void;
    random(): number;
    shared: { get(key: string): any; set(key: string, value: unknown): void; increment(key: string): number };
    noteStations(): void;
  }
  export interface GoalResult {
    ok: boolean;
    reason?: string;
    [key: string]: any;
  }
  export class Goal {
    static id: string;
    static facet: string;
    static description: string;
    static defaults: Record<string, any>;
    static advancement: string | string[] | null;
    static stage: number;
    static covers(data: { registry: import('azaleajs:registry').Registry; classes: import('azaleajs:classes').ClassTable }): Record<string, string[]>;
    static choose(params: Record<string, any>, ctx: GoalContext): Record<string, any>;
    constructor(params?: Record<string, any>);
    params: Record<string, any>;
    state: Record<string, any>;
    readonly id: string;
    readonly label: string;
    needs(ctx: GoalContext): { item: string; count: number }[];
    done(ctx: GoalContext): boolean;
    reachability(ctx: GoalContext): number;
    opportunity(perception: Perception, ctx: GoalContext): number;
    run(ctx: GoalContext): Promise<GoalResult>;
  }
  export function carried(ctx: GoalContext, item: string): number;
  export function bestCarried(ctx: GoalContext, className: string, kind?: string | null): { item: string; tier: number } | null;
  export function plannerWorld(ctx: GoalContext): PlannerWorld;
  export function obtain(ctx: GoalContext, item: string, count?: number, options?: { maxSteps?: number }): Promise<GoalResult>;
  export function doStep(ctx: GoalContext, step: PlanNode): Promise<GoalResult>;
  /** A leg of 36 to 56 blocks on the heading it last kept, turning from sea and walls, back toward home past 320. */
  export function explore(ctx: GoalContext, options?: { purpose?: string }): Promise<GoalResult>;
  export function fight(ctx: GoalContext, target: Entity, options?: { timeoutMillis?: number }): Promise<GoalResult>;
  /** The mob to go for: calm ones near and on its level first, none that got away lately. */
  export function preyFor(ctx: GoalContext, accepts: (entity: Entity) => boolean, maxDistance?: number): Entity | null;
  /** Hunts until `kills` died or `tries` chases failed, the next prey after each. */
  export function huntDown(ctx: GoalContext, accepts: (entity: Entity) => boolean, options?: { kills?: number; tries?: number; maxDistance?: number }): Promise<GoalResult & { kills: number }>;
  /** The logs trees grow. */
  export function naturalLogs(): string[];
  export function isLog(block: string): boolean;
  /** Remembers a spot where blocks of a group were seen (a few per group). */
  export function remember(ctx: GoalContext, group: string, spot: { x: number; y: number; z: number }): void;
  /** Whether the bot is at its base. */
  export function nearHome(ctx: GoalContext): boolean;
  /** Picks up the crafting table it put down away from home. */
  export function retrieveTable(ctx: GoalContext): Promise<void>;
  export function obtainable(item: string): boolean;
  export function advancementItems(advancement: import('azaleajs:registry').AdvancementData): string[][] | null;
  /** Whether a player never hits it: a trader (by class flag) or a golem. */
  export function neverHit(entity: Entity | null): boolean;
  /** What getting the items costs from here by the need-tree; Infinity when one has no way. */
  export function needsCost(ctx: GoalContext, needs: [string, number][]): number;
  /** Free slots of the player's own 36. */
  export function freeSlots(ctx: GoalContext): number;
  /** Makes room in a full pack: the home chest takes the surplus, else the junk beyond what is kept is thrown out. */
  export function makeRoom(ctx: GoalContext, options?: { wanted?: number }): Promise<number>;
  /** The home chest ({ position, items, home: true } in ctx.progress.chests), or null. */
  export function homeChest(ctx: GoalContext): { position: { x: number; y: number; z: number }; items?: Record<string, number>; home?: boolean } | null;
  export function noteChest(ctx: GoalContext, position: { x: number; y: number; z: number }, moved: Record<string, number> | undefined, sign: 1 | -1): void;
  /** The surplus beyond its kit into the home chest. */
  export function stashSurplus(ctx: GoalContext): Promise<number>;
  /** The kit back out of the home chest after a death. */
  export function restock(ctx: GoalContext): Promise<GoalResult & { moved?: Record<string, number> }>;
  /** Grown crops of a block within `maxDistance`. */
  export function grownCrops(player: Player, block: string, maxDistance?: number): import('azaleajs:vec3').Vec3[];
  /** Remembers a merchant's offers (the planner's trade source). */
  export function noteOffers(ctx: GoalContext, merchant: Entity, offers: import('azaleajs:skills').Offer[]): void;
  /** The biome it stands in, noted (and counted as evidence) the first time. */
  export function noteBiome(ctx: GoalContext): string | null;
}

declare module 'azaleajs:pursuit' {
  import { Archetype } from 'azaleajs:archetype';
  import { Goal, GoalContext, Progress } from 'azaleajs:goals';
  /** One line of an archetype's goal list. */
  export type GoalEntry = { goal: string; weight?: number; params?: Record<string, any> } | { facet: string; weight?: number; params?: Record<string, any> } | { rest: number };
  export interface ExpandedEntry {
    id: string;
    Goal: typeof Goal;
    weight: number;
    params: Record<string, any>;
    rest: boolean;
    instance?: Goal;
  }
  export function expandGoals(list: GoalEntry[], known: Map<string, typeof Goal>, options?: Record<string, any>): ExpandedEntry[];
  export function scoreEntry(entry: ExpandedEntry, ctx: GoalContext, perception: import('azaleajs:senses').Perception | null, stagesDone: number): number;
  export class Pursuit extends Archetype {
    static takesGoals: boolean;
    progress: Progress;
    entries: ExpandedEntry[];
    current: ExpandedEntry | null;
    ctx: GoalContext;
    stagesDone(): number;
    /** The furthest stage reached, kept through deaths. */
    noteStages(): number;
    choose(): ExpandedEntry | null;
    /** For the Brain's stuck detector. */
    describeState(): { key: string; idle: boolean };
    unstick(): void;
    force(id: string, params?: Record<string, any>): void;
    clearForced(): void;
    describe(): Record<string, any>;
    describeGoals(): Record<string, any>[];
  }
  export const pursuits: Map<string, Pursuit>;
  export function pursuitTool(tool: string, input: Record<string, any>): unknown;
}

declare module 'azaleajs:facets' {
  /** The report's `facets` from the run's counters: goals attempted, achieved and never attempted per facet, the
   * catalogue's facets achieved by the evidence (advancements, statistics); null when no bot pursued goals. */
  export function facetsSection(counters: Record<string, number>): Promise<{
    goals: Record<string, { attempted: Record<string, number>; achieved: Record<string, number>; neverAttempted: string[] }>;
    catalogue: Record<string, { total: number; covered: number; achieved: number; examples: string[] }> | null;
    evidence: { advancements: Record<string, number>; stats: Record<string, number> };
  } | null>;
}

declare module 'azaleajs:goals/catalogue' {
  export function facets(): Promise<Map<string, string[]>>;
  export function coverage(goals?: Map<string, typeof import('azaleajs:goals').Goal> | null): Promise<Map<string, string[]>>;
  export function parseList(text: string | null): Map<string, string>;
  export function catalogue(options?: { goals?: Map<string, any> | null; unreached?: Map<string, string> | null; pending?: Map<string, string> | null }): Promise<{
    facets: Record<string, number>; covered: Record<string, number>; unreached: Record<string, number>; pending: Record<string, number>;
    missing: string[]; stale: string[]; uncovered: string[];
  }>;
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
