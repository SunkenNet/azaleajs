//! The game data from the server jar (`azaleajs_assets::server_data`) as `azaleajs:registry` asks for it: recipes by
//! what they make, what blocks and entities drop (their loot tables, simplified), tags, advancements, biome and
//! structure ids and the English names.
//!
//! Loaded the first time a script asks (the jar is fetched then if it is not cached), once per process, and shared by
//! every runtime; a run that never asks pays nothing.
//!
//! Loot tables are read for one ordinary case, not rolled: an unenchanted tool (or the hand, or "a correct tool"), no
//! Fortune or Looting, an adult mob killed by a player with nothing special about the kill, a crop fully grown, a door's
//! lower half. Chances multiply through the pool, entry and condition; a pool's entries share its roll by weight.

use std::collections::{HashMap, HashSet};
use std::path::PathBuf;
use std::str::FromStr;
use std::sync::{Arc, OnceLock};

use anyhow::{Context, Result, anyhow, bail};
use azalea::registry::builtin::{BlockKind, ItemKind};
use parking_lot::Mutex;
use serde_json::{Map, Value, json};

use crate::classify::short_name;

/// How deep loot tables may refer to each other (and tags and predicates nest).
const MAX_DEPTH: usize = 8;

type Loaded = Option<Result<Arc<GameData>, String>>;
static LOADED: OnceLock<Mutex<Loaded>> = OnceLock::new();

/// The game data of the version this client speaks, loaded on first use (fetching the server jar when it is not
/// cached); the error when it cannot be had (offline with nothing cached), kept so later calls fail at once.
pub fn shared() -> Result<Arc<GameData>, String> {
    let mut loaded = LOADED.get_or_init(Default::default).lock();
    if let Some(result) = loaded.as_ref() {
        return result.clone();
    }
    let result = (|| -> Result<Arc<GameData>> {
        let version = azalea::protocol::packets::VERSION_NAME;
        let file = match std::env::var_os("AZALEAJS_SERVER_DATA") {
            Some(file) => PathBuf::from(file),
            None => azaleajs_assets::fetch_server_data(version, &azaleajs_assets::default_data_root())?,
        };
        let bytes = std::fs::read(&file).with_context(|| format!("reading {}", file.display()))?;
        let bundle: Value = serde_json::from_slice(&bytes).with_context(|| format!("parsing {}", file.display()))?;
        Ok(Arc::new(GameData::from_bundle(bundle)?))
    })()
    .map_err(|error| format!("the game data could not be loaded: {error:#}"));
    *loaded = Some(result.clone());
    result
}

/// Whether [`shared`] can load without the network: the data file or the server jar is cached (tests skip without).
pub fn available_offline() -> bool {
    let version = azalea::protocol::packets::VERSION_NAME;
    std::env::var_os("AZALEAJS_SERVER_DATA").is_some()
        || azaleajs_assets::server_data::server_data_file(&azaleajs_assets::default_data_root(), version).is_file()
        || azaleajs_assets::server_data::server_jar_path(version).is_file()
}

/// Answers one question from `azaleajs:registry` (`what` and its JSON arguments).
pub fn query(what: &str, args: &Value) -> Result<Value> {
    let data = shared().map_err(|error| anyhow!(error))?;
    data.query(what, args)
}

/// One loot outcome: the item, how many per roll (min to max) and how likely it is at all.
#[derive(Clone, Debug, PartialEq)]
pub struct Drop {
    pub item: String,
    pub min: f64,
    pub max: f64,
    pub chance: f64,
}

/// What a loot table is read for (see the module's note).
#[derive(Clone, Copy, Debug, Default)]
pub struct LootContext<'a> {
    /// The block being broken (match_block conditions), without its namespace.
    pub block: Option<&'a str>,
    /// The tool in hand, without its namespace; None is the hand.
    pub tool: Option<&'a str>,
    /// Any tool correct for the block, unenchanted (not shears): what a bot that brought the right tool gets.
    pub any_correct_tool: bool,
    pub silk_touch: bool,
    pub killed_by_player: bool,
}

/// item -> (blocks, entities) that drop it.
type Sources = HashMap<String, (Vec<String>, Vec<String>)>;

pub struct GameData {
    pub version: String,
    files: Map<String, Value>,
    lang: Map<String, Value>,
    biomes: Vec<String>,
    structures: Vec<String>,
    /// Tags with every `#tag` in them expanded, by `<registry>/<name>` (`item/planks`, `block/mineable/pickaxe`).
    tags: HashMap<String, Vec<String>>,
    /// Every recipe, normalised (see [`GameData::recipe_json`]).
    recipes: Vec<Value>,
    /// Recipe indexes by the item they make.
    by_result: HashMap<String, Vec<usize>>,
    /// Built on first use: item -> blocks and entities that drop it.
    sources: OnceLock<Sources>,
}

impl GameData {
    /// Reads the file `azaleajs_assets::server_data` writes.
    pub fn from_bundle(bundle: Value) -> Result<GameData> {
        let Value::Object(mut bundle) = bundle else {
            bail!("the game data is not an object");
        };
        let files = match bundle.remove("files") {
            Some(Value::Object(files)) => files,
            _ => bail!("the game data has no files"),
        };
        let list = |value: Option<Value>| -> Vec<String> {
            value
                .and_then(|value| value.as_array().cloned())
                .unwrap_or_default()
                .iter()
                .filter_map(|id| id.as_str().map(str::to_owned))
                .collect()
        };
        let mut data = GameData {
            version: bundle.get("version").and_then(Value::as_str).unwrap_or_default().to_owned(),
            lang: match bundle.remove("lang") {
                Some(Value::Object(lang)) => lang,
                _ => Map::new(),
            },
            biomes: list(bundle.remove("biomes")),
            structures: list(bundle.remove("structures")),
            files,
            tags: HashMap::new(),
            recipes: Vec::new(),
            by_result: HashMap::new(),
            sources: OnceLock::new(),
        };
        data.tags = data.expand_tags();
        let mut recipes = Vec::new();
        for (path, raw) in &data.files {
            if let Some(id) = path.strip_prefix("recipe/")
                && let Some(recipe) = data.recipe_json(id, raw)
            {
                recipes.push(recipe);
            }
        }
        recipes.sort_by(|a, b| a["id"].as_str().cmp(&b["id"].as_str()));
        for (index, recipe) in recipes.iter().enumerate() {
            if let Some(item) = recipe["result"]["item"].as_str() {
                data.by_result.entry(item.to_owned()).or_default().push(index);
            }
        }
        data.recipes = recipes;
        Ok(data)
    }

    pub fn query(&self, what: &str, args: &Value) -> Result<Value> {
        let text = |key: &str| args.get(key).and_then(Value::as_str);
        let needs = |key: &str| text(key).ok_or_else(|| anyhow!("{what} needs `{key}`"));
        Ok(match what {
            "version" => json!(self.version),
            "recipesFor" => json!(self.recipes_for(short_name(needs("item")?))),
            "recipes" => json!(
                self.recipes
                    .iter()
                    .map(|recipe| json!({ "id": recipe["id"], "type": recipe["type"], "result": recipe["result"] }))
                    .collect::<Vec<_>>()
            ),
            "recipe" => {
                let id = short_name(needs("id")?);
                self.recipes.iter().find(|recipe| recipe["id"] == id).cloned().unwrap_or(Value::Null)
            }
            "dropsOf" => {
                let block = short_name(needs("block")?);
                let tool = text("tool").map(short_name);
                let silk = args.get("silkTouch").and_then(Value::as_bool).unwrap_or(false);
                drops_json(&self.block_drops(block, tool, silk)?)
            }
            "entityDrops" => {
                let entity = short_name(needs("entity")?);
                let context = LootContext {
                    killed_by_player: args.get("killedByPlayer").and_then(Value::as_bool).unwrap_or(true),
                    ..Default::default()
                };
                drops_json(&self.table_drops(&format!("entities/{entity}"), &context, 0))
            }
            "lootOf" => {
                let table = short_name(needs("table")?);
                let context = LootContext { killed_by_player: true, ..Default::default() };
                drops_json(&self.table_drops(table, &context, 0))
            }
            "tag" => {
                let registry = text("registry").unwrap_or("item");
                let name = short_name(needs("name")?.trim_start_matches('#'));
                self.tags.get(&format!("{registry}/{name}")).map(|items| json!(items)).unwrap_or(Value::Null)
            }
            "tags" => {
                let prefix = format!("{}/", text("registry").unwrap_or("item"));
                let mut names: Vec<&str> = self.tags.keys().filter_map(|key| key.strip_prefix(&prefix)).collect();
                names.sort_unstable();
                json!(names)
            }
            "advancements" => {
                let all = args.get("all").and_then(Value::as_bool).unwrap_or(false);
                let mut list = Vec::new();
                for (path, raw) in &self.files {
                    if let Some(id) = path.strip_prefix("advancement/")
                        && (all || raw.get("display").is_some())
                    {
                        list.push(self.advancement_json(id, raw));
                    }
                }
                json!(list)
            }
            "advancement" => {
                let id = short_name(needs("id")?);
                self.files
                    .get(&format!("advancement/{id}"))
                    .map(|raw| self.advancement_json(id, raw))
                    .unwrap_or(Value::Null)
            }
            "sourcesOf" => {
                let item = short_name(needs("item")?);
                let (blocks, entities) = self.sources().get(item).cloned().unwrap_or_default();
                let recipes: Vec<&Value> = self
                    .by_result
                    .get(item)
                    .map(|list| list.iter().map(|&index| &self.recipes[index]["id"]).collect())
                    .unwrap_or_default();
                json!({ "recipes": recipes, "blocks": blocks, "entities": entities })
            }
            "biomes" => json!(self.biomes),
            "structures" => json!(self.structures),
            "translate" => self.lang.get(needs("key")?).cloned().unwrap_or(Value::Null),
            other => bail!("no game data query `{other}`"),
        })
    }

    /// The recipes that make `item` (without its namespace), normalised.
    pub fn recipes_for(&self, item: &str) -> Vec<Value> {
        self.by_result
            .get(item)
            .map(|list| list.iter().map(|&index| self.recipes[index].clone()).collect())
            .unwrap_or_default()
    }

    /// The expanded members of a tag (`item/planks`), without namespaces.
    pub fn tag(&self, key: &str) -> Option<&[String]> {
        self.tags.get(key).map(Vec::as_slice)
    }

    fn expand_tags(&self) -> HashMap<String, Vec<String>> {
        let mut out = HashMap::new();
        for path in self.files.keys() {
            if let Some(key) = path.strip_prefix("tags/") {
                let mut seen = HashSet::new();
                let mut members = Vec::new();
                self.expand_tag(key, &mut seen, &mut members, 0);
                out.insert(key.to_owned(), members);
            }
        }
        out
    }

    fn expand_tag(&self, key: &str, seen: &mut HashSet<String>, members: &mut Vec<String>, depth: usize) {
        if depth > MAX_DEPTH * 2 || !seen.insert(key.to_owned()) {
            return;
        }
        let Some(values) = self.files.get(&format!("tags/{key}")).and_then(|tag| tag["values"].as_array()) else {
            return;
        };
        let registry = tag_registry(key);
        for value in values {
            // `"minecraft:x"`, `"#minecraft:tag"` or `{ "id": ..., "required": false }`
            let Some(id) = value.as_str().or_else(|| value.get("id").and_then(Value::as_str)) else {
                continue;
            };
            match id.strip_prefix('#') {
                Some(nested) => {
                    self.expand_tag(&format!("{registry}/{}", short_name(nested)), seen, members, depth + 1)
                }
                None => {
                    let id = short_name(id).to_owned();
                    if !members.contains(&id) {
                        members.push(id);
                    }
                }
            }
        }
    }

    /// The items an ingredient accepts: `"minecraft:x"`, `"#minecraft:tag"` (item tags), a list of those, or an object
    /// with `item` or `tag`.
    fn ingredient(&self, value: &Value) -> Vec<String> {
        match value {
            Value::String(id) => match id.strip_prefix('#') {
                Some(tag) => self.tag(&format!("item/{}", short_name(tag))).map(<[String]>::to_vec).unwrap_or_default(),
                None => vec![short_name(id).to_owned()],
            },
            Value::Array(list) => {
                let mut out: Vec<String> = Vec::new();
                for entry in list {
                    for item in self.ingredient(entry) {
                        if !out.contains(&item) {
                            out.push(item);
                        }
                    }
                }
                out
            }
            Value::Object(object) => {
                if let Some(tag) = object.get("tag").and_then(Value::as_str) {
                    self.ingredient(&json!(format!("#{tag}")))
                } else {
                    object
                        .get("item")
                        .or_else(|| object.get("id"))
                        .map(|item| self.ingredient(item))
                        .unwrap_or_default()
                }
            }
            _ => Vec::new(),
        }
    }

    /// A recipe as scripts use it:
    /// `{ id, type, station, result: { item, count }, ingredients: [[alternatives...]...], needs: [{ items, count }],
    ///   pattern?, key?, width?, height?, cookingTime?, experience? }`.
    /// `ingredients` is one entry per item put in (shaped: the pattern's cells in reading order, blanks left out), each
    /// the items that may go there; `needs` the same totalled by alternatives. `station` is where it is made: 'inventory'
    /// (the 2x2 grid, a crafting table works too), 'crafting_table', 'furnace', 'blast_furnace', 'smoker', 'campfire',
    /// 'stonecutter' or 'smithing_table'. Recipes with no fixed result (dyeing armour, fireworks, map copies...) are
    /// left out.
    fn recipe_json(&self, id: &str, raw: &Value) -> Option<Value> {
        let kind = short_name(raw["type"].as_str()?);
        let result = match &raw["result"] {
            Value::String(item) => json!({ "item": short_name(item), "count": 1 }),
            Value::Object(result) => {
                let item = result.get("id").or_else(|| result.get("item")).and_then(Value::as_str)?;
                json!({ "item": short_name(item), "count": result.get("count").and_then(Value::as_u64).unwrap_or(1) })
            }
            _ => return None,
        };
        let mut out = json!({ "id": id, "type": kind, "result": result });
        if let Some(group) = raw.get("group") {
            out["group"] = group.clone();
        }
        let ingredients: Vec<Vec<String>> = match kind {
            "crafting_shaped" => {
                let rows: Vec<&str> = raw["pattern"].as_array()?.iter().filter_map(Value::as_str).collect();
                let mut key = Map::new();
                let mut alternatives = HashMap::new();
                for (symbol, value) in raw["key"].as_object()? {
                    let items = self.ingredient(value);
                    key.insert(symbol.clone(), json!(items));
                    alternatives.insert(symbol.chars().next()?, items);
                }
                let width = rows.iter().map(|row| row.chars().count()).max().unwrap_or(0);
                out["pattern"] = json!(rows);
                out["key"] = Value::Object(key);
                out["width"] = json!(width);
                out["height"] = json!(rows.len());
                rows.iter()
                    .flat_map(|row| row.chars())
                    .filter_map(|symbol| alternatives.get(&symbol).cloned())
                    .collect()
            }
            "crafting_shapeless" => raw["ingredients"].as_array()?.iter().map(|value| self.ingredient(value)).collect(),
            "crafting_transmute" => vec![self.ingredient(&raw["input"]), self.ingredient(&raw["material"])],
            "smelting" | "blasting" | "smoking" | "campfire_cooking" | "stonecutting" => {
                if kind != "stonecutting" {
                    out["cookingTime"] = raw.get("cookingtime").cloned().unwrap_or(json!(200));
                    out["experience"] = raw.get("experience").cloned().unwrap_or(json!(0));
                }
                vec![self.ingredient(&raw["ingredient"])]
            }
            "smithing_transform" => {
                vec![
                    self.ingredient(&raw["template"]),
                    self.ingredient(&raw["base"]),
                    self.ingredient(&raw["addition"]),
                ]
            }
            _ => return None,
        };
        if ingredients.iter().any(Vec::is_empty) {
            return None;
        }
        let small = match kind {
            "crafting_shaped" => out["width"].as_u64() <= Some(2) && out["height"].as_u64() <= Some(2),
            _ => ingredients.len() <= 4,
        };
        let station = match kind {
            "crafting_shaped" | "crafting_shapeless" | "crafting_transmute" if small => "inventory",
            "crafting_shaped" | "crafting_shapeless" | "crafting_transmute" => "crafting_table",
            "smelting" => "furnace",
            "blasting" => "blast_furnace",
            "smoking" => "smoker",
            "campfire_cooking" => "campfire",
            "stonecutting" => "stonecutter",
            _ => "smithing_table",
        };
        out["station"] = json!(station);
        let mut needs: Vec<(Vec<String>, u32)> = Vec::new();
        for items in &ingredients {
            match needs.iter_mut().find(|(seen, _)| seen == items) {
                Some((_, count)) => *count += 1,
                None => needs.push((items.clone(), 1)),
            }
        }
        out["needs"] =
            json!(needs.iter().map(|(items, count)| json!({ "items": items, "count": count })).collect::<Vec<_>>());
        out["ingredients"] = json!(ingredients);
        Some(out)
    }

    fn advancement_json(&self, id: &str, raw: &Value) -> Value {
        let display = raw.get("display");
        let text = |value: Option<&Value>| -> Value {
            match value {
                Some(Value::String(text)) => json!(text),
                Some(Value::Object(component)) => {
                    if let Some(key) = component.get("translate").and_then(Value::as_str) {
                        self.lang.get(key).cloned().unwrap_or_else(|| json!(key))
                    } else {
                        component.get("text").cloned().unwrap_or(Value::Null)
                    }
                }
                _ => Value::Null,
            }
        };
        let criteria: Map<String, Value> = raw["criteria"]
            .as_object()
            .map(|criteria| {
                criteria
                    .iter()
                    .map(|(name, criterion)| (name.clone(), json!(criterion["trigger"].as_str().map(short_name))))
                    .collect()
            })
            .unwrap_or_default();
        // What each criterion asks (the items an inventory_changed wants, the entity a kill names...), as the jar has
        // it: goals read it to say which advancements they cover.
        let conditions: Map<String, Value> = raw["criteria"]
            .as_object()
            .map(|criteria| {
                criteria
                    .iter()
                    .filter_map(|(name, criterion)| {
                        criterion.get("conditions").map(|value| (name.clone(), value.clone()))
                    })
                    .collect()
            })
            .unwrap_or_default();
        // Without `requirements` every criterion is needed.
        let requirements = raw
            .get("requirements")
            .cloned()
            .unwrap_or_else(|| json!(criteria.keys().map(|name| vec![name]).collect::<Vec<_>>()));
        json!({
            "id": id,
            "parent": raw["parent"].as_str().map(short_name),
            "title": text(display.and_then(|display| display.get("title"))),
            "description": text(display.and_then(|display| display.get("description"))),
            "icon": display.and_then(|display| display["icon"]["id"].as_str()).map(short_name),
            "frame": display.map(|display| display.get("frame").and_then(Value::as_str).unwrap_or("task")),
            "hidden": display.and_then(|display| display.get("hidden")).and_then(Value::as_bool).unwrap_or(false),
            "criteria": criteria,
            "conditions": conditions,
            "requirements": requirements,
        })
    }

    /// What breaking `block` with `tool` (None: the hand) drops. Nothing when the block needs a correct tool and this
    /// is not one (vanilla drops nothing then, whatever the table says).
    pub fn block_drops(&self, block: &str, tool: Option<&str>, silk_touch: bool) -> Result<Vec<Drop>> {
        let kind = BlockKind::from_str(&format!("minecraft:{block}")).map_err(|_| anyhow!("no block `{block}`"))?;
        let item = match tool {
            Some(tool) => {
                Some(ItemKind::from_str(&format!("minecraft:{tool}")).map_err(|_| anyhow!("no item `{tool}`"))?)
            }
            None => None,
        };
        if !crate::registry::drops_with(kind, item) {
            return Ok(Vec::new());
        }
        let context =
            LootContext { block: Some(block), tool, silk_touch, killed_by_player: true, ..Default::default() };
        Ok(self.table_drops(&self.block_table(block), &context, 0))
    }

    /// The loot table a block drops by: its own, else the standing form's for a wall form (`oak_wall_sign` drops as
    /// `oak_sign`, `wall_torch` as `torch`).
    fn block_table(&self, block: &str) -> String {
        let own = format!("blocks/{block}");
        if self.files.contains_key(&format!("loot_table/{own}")) {
            return own;
        }
        format!("blocks/{}", block.replacen("wall_", "", 1))
    }

    /// The table's outcomes for `context`, one per item (pools that give the same item add up).
    pub fn table_drops(&self, table: &str, context: &LootContext, depth: usize) -> Vec<Drop> {
        let Some(raw) = self.files.get(&format!("loot_table/{}", short_name(table))) else {
            return Vec::new();
        };
        self.inline_table_drops(raw, context, depth)
    }

    fn inline_table_drops(&self, raw: &Value, context: &LootContext, depth: usize) -> Vec<Drop> {
        let mut out: Vec<Drop> = Vec::new();
        if depth > MAX_DEPTH {
            return out;
        }
        for pool in raw["pools"].as_array().into_iter().flatten() {
            let chance = self.conditions(pool, context, depth);
            if chance <= 0.0 {
                continue;
            }
            let (rolls_min, rolls_max) = number_range(&pool["rolls"]);
            let mut candidates = Vec::new();
            for entry in pool["entries"].as_array().into_iter().flatten() {
                self.expand_entry(entry, 1.0, context, depth, &mut candidates);
            }
            let total: f64 = candidates.iter().map(|candidate: &Candidate| candidate.weight).sum();
            if total <= 0.0 {
                continue;
            }
            for candidate in candidates {
                let pick = chance * candidate.chance * candidate.weight / total;
                for drop in candidate.drops {
                    let chance = (drop.chance * pick).min(1.0);
                    let min = if chance >= 1.0 { drop.min * rolls_min } else { 0.0 };
                    add_drop(&mut out, Drop { item: drop.item, min, max: drop.max * rolls_max, chance });
                }
            }
        }
        out
    }

    fn expand_entry(&self, entry: &Value, chance: f64, context: &LootContext, depth: usize, out: &mut Vec<Candidate>) {
        let chance = chance * self.conditions(entry, context, depth);
        if chance <= 0.0 || depth > MAX_DEPTH {
            return;
        }
        let weight = entry.get("weight").and_then(Value::as_f64).unwrap_or(1.0);
        let single = |item: &str| {
            let (min, max) = count_range(entry);
            Drop { item: short_name(item).to_owned(), min, max, chance: 1.0 }
        };
        match entry["type"].as_str().map(short_name).unwrap_or_default() {
            "item" => {
                if let Some(name) = entry["name"].as_str() {
                    out.push(Candidate { weight, chance, drops: vec![single(name)] });
                }
            }
            "tag" => {
                let name = entry["name"].as_str().map(short_name).unwrap_or_default();
                let items = self.tag(&format!("item/{name}")).unwrap_or_default();
                if entry.get("expand").and_then(Value::as_bool).unwrap_or(false) {
                    for item in items {
                        out.push(Candidate { weight, chance, drops: vec![single(item)] });
                    }
                } else {
                    out.push(Candidate { weight, chance, drops: items.iter().map(|item| single(item)).collect() });
                }
            }
            "loot_table" => {
                let drops = match &entry["value"] {
                    Value::String(table) => self.table_drops(table, context, depth + 1),
                    table @ Value::Object(_) => self.inline_table_drops(table, context, depth + 1),
                    _ => Vec::new(),
                };
                out.push(Candidate { weight, chance, drops });
            }
            "empty" => out.push(Candidate { weight, chance, drops: Vec::new() }),
            // The first child whose conditions hold; a child that only may hold (a chance) lets the next ones in too.
            "alternatives" => {
                for child in entry["children"].as_array().into_iter().flatten() {
                    let holds = self.conditions(child, context, depth);
                    if holds > 0.0 {
                        self.expand_entry(child, chance, context, depth + 1, out);
                    }
                    if holds >= 1.0 {
                        break;
                    }
                }
            }
            "group" | "sequence" => {
                for child in entry["children"].as_array().into_iter().flatten() {
                    self.expand_entry(child, chance, context, depth + 1, out);
                }
            }
            // `dynamic` (a shulker box's contents...) and anything newer: nothing a bot plans with.
            _ => {}
        }
    }

    /// The chance that a pool's or entry's conditions (`condition`/`conditions`, one or a list) hold.
    fn conditions(&self, holder: &Value, context: &LootContext, depth: usize) -> f64 {
        let mut chance = 1.0;
        for key in ["condition", "conditions"] {
            if let Some(value) = holder.get(key) {
                chance *= self.condition(value, context, depth);
            }
        }
        chance
    }

    fn condition(&self, value: &Value, context: &LootContext, depth: usize) -> f64 {
        if depth > MAX_DEPTH * 2 {
            return 0.0;
        }
        let object = match value {
            // a predicate file: `minecraft:tool/can_silk_touch`
            Value::String(reference) => {
                return self
                    .files
                    .get(&format!("predicate/{}", short_name(reference)))
                    .map(|predicate| self.condition(predicate, context, depth + 1))
                    .unwrap_or(0.0);
            }
            Value::Array(list) => return list.iter().map(|term| self.condition(term, context, depth + 1)).product(),
            Value::Object(object) => object,
            _ => return 1.0,
        };
        let terms = || object.get("terms").and_then(Value::as_array).into_iter().flatten();
        match object.get("type").and_then(Value::as_str).map(short_name).unwrap_or_default() {
            "survives_explosion" => 1.0,
            "killed_by_player" => f64::from(u8::from(context.killed_by_player)),
            "random_chance" => number_mean(&object["chance"]),
            "random_chance_with_enchanted_bonus" => number_mean(&object["unenchanted_chance"]),
            "table_bonus" => object["chances"].get(0).and_then(Value::as_f64).unwrap_or(0.0),
            "inverted" => 1.0 - self.condition(&object["term"], context, depth + 1),
            "all_of" => terms().map(|term| self.condition(term, context, depth + 1)).product(),
            "any_of" => 1.0 - terms().map(|term| 1.0 - self.condition(term, context, depth + 1)).product::<f64>(),
            "reference" => self.condition(&object["name"], context, depth + 1),
            "match_tool" => self.match_tool(&object["predicate"], context),
            // The broken block in the state that drops (grown, lower half), if it is this block at all.
            "match_block" | "block_state_property" => {
                let blocks = object.get("blocks").or_else(|| object.get("block")).unwrap_or(&Value::Null);
                match (context.block, blocks) {
                    (Some(_), Value::Null) => 1.0,
                    (Some(block), blocks) => f64::from(u8::from(self.names_match(blocks, "block", block))),
                    (None, _) => 0.0,
                }
            }
            // An ordinary adult mob that is not burning, riding or killed with an enchanted weapon; whatever its colour
            // or size, the first variant listed.
            "entity_properties" => {
                let predicate = &object["predicate"];
                let ordinary =
                    ["minecraft:flags", "flags", "minecraft:vehicle", "vehicle", "minecraft:equipment", "equipment"]
                        .iter()
                        .all(|key| predicate.get(key).is_none());
                f64::from(u8::from(ordinary && object.get("entity").and_then(Value::as_str) == Some("this")))
            }
            // killed by something other than a player, weather, places, times, scores, enchantments in effect
            _ => 0.0,
        }
    }

    /// A `match_tool` predicate against the tool in context.
    fn match_tool(&self, predicate: &Value, context: &LootContext) -> f64 {
        let enchanted = predicate.get("predicates").and_then(|predicates| predicates.get("minecraft:enchantments"));
        if let Some(enchantments) = enchanted {
            let silk = enchantments
                .as_array()
                .into_iter()
                .flatten()
                .all(|entry| entry["enchantments"].as_str().map(short_name) == Some("silk_touch"));
            if !(silk && context.silk_touch) {
                return 0.0;
            }
        }
        if let Some(items) = predicate.get("items") {
            let Some(tool) = context.tool else {
                return 0.0;
            };
            return f64::from(u8::from(self.names_match(items, "item", tool)));
        }
        f64::from(u8::from(context.tool.is_some() || context.any_correct_tool))
    }

    /// Whether `name` is in a registry-name list: `"minecraft:x"`, `"#minecraft:tag"` or a list of those.
    fn names_match(&self, value: &Value, registry: &str, name: &str) -> bool {
        match value {
            Value::String(id) => match id.strip_prefix('#') {
                Some(tag) => self
                    .tag(&format!("{registry}/{}", short_name(tag)))
                    .is_some_and(|members| members.iter().any(|member| member == name)),
                None => short_name(id) == name,
            },
            Value::Array(list) => list.iter().any(|entry| self.names_match(entry, registry, name)),
            _ => false,
        }
    }

    /// item -> (blocks, entities) that drop it: every block broken with a correct tool, every mob killed by a player.
    fn sources(&self) -> &Sources {
        self.sources.get_or_init(|| {
            let mut out = Sources::new();
            for path in self.files.keys() {
                let Some(table) = path.strip_prefix("loot_table/") else {
                    continue;
                };
                if let Some(block) = table.strip_prefix("blocks/") {
                    let context = LootContext {
                        block: Some(block),
                        any_correct_tool: true,
                        killed_by_player: true,
                        ..Default::default()
                    };
                    for drop in self.table_drops(table, &context, 0) {
                        out.entry(drop.item).or_default().0.push(block.to_owned());
                    }
                } else if let Some(entity) = table.strip_prefix("entities/").filter(|entity| !entity.contains('/')) {
                    let context = LootContext { killed_by_player: true, ..Default::default() };
                    for drop in self.table_drops(table, &context, 0) {
                        out.entry(drop.item).or_default().1.push(entity.to_owned());
                    }
                }
            }
            out
        })
    }
}

struct Candidate {
    weight: f64,
    chance: f64,
    drops: Vec<Drop>,
}

/// `tags/<registry>/<name>` -> the registry: one folder (`item`, `block`, `entity_type`), two under `worldgen/`.
fn tag_registry(key: &str) -> &str {
    let mut parts = key.splitn(3, '/');
    let first = parts.next().unwrap_or_default();
    if first == "worldgen"
        && let Some(second) = parts.next()
    {
        return &key[..first.len() + 1 + second.len()];
    }
    first
}

fn add_drop(out: &mut Vec<Drop>, drop: Drop) {
    match out.iter_mut().find(|seen| seen.item == drop.item) {
        Some(seen) => {
            seen.min += drop.min;
            seen.max += drop.max;
            seen.chance = 1.0 - (1.0 - seen.chance) * (1.0 - drop.chance);
        }
        None => out.push(drop),
    }
}

fn drops_json(drops: &[Drop]) -> Value {
    let round = |value: f64| (value * 10_000.0).round() / 10_000.0;
    json!(
        drops
            .iter()
            .map(|drop| json!({ "item": drop.item, "min": round(drop.min), "max": round(drop.max), "chance": round(drop.chance) }))
            .collect::<Vec<_>>()
    )
}

/// A number provider's range: a number, `constant`, `uniform` (min and max, themselves providers) or `binomial`
/// (0 to n); others (scores, enchantment levels) as 0 to 1.
fn number_range(value: &Value) -> (f64, f64) {
    if let Some(number) = value.as_f64() {
        return (number, number);
    }
    match value.get("type").and_then(Value::as_str).map(short_name).unwrap_or("uniform") {
        "constant" => {
            let number = value["value"].as_f64().unwrap_or(0.0);
            (number, number)
        }
        "uniform" => (number_range(&value["min"]).0, number_range(&value["max"]).1),
        "binomial" => (0.0, number_range(&value["n"]).1),
        "linear" => {
            let base = value["base"].as_f64().unwrap_or(0.0);
            (base, base)
        }
        _ => (0.0, 1.0),
    }
}

fn number_mean(value: &Value) -> f64 {
    let (min, max) = number_range(value);
    (min + max) / 2.0
}

/// How many one roll of an item entry gives: 1, changed by its `set_count` and `limit_count` functions
/// (`functions` or 26.3's `modifier`, one or a list). Bonuses for Fortune and Looting are left out.
fn count_range(entry: &Value) -> (f64, f64) {
    let mut range = (1.0, 1.0);
    for key in ["functions", "modifier"] {
        let functions: Vec<&Value> = match entry.get(key) {
            Some(Value::Array(list)) => list.iter().collect(),
            Some(function @ Value::Object(_)) => vec![function],
            _ => continue,
        };
        for function in functions {
            match function["type"].as_str().map(short_name).unwrap_or_default() {
                "set_count" => {
                    let (min, max) = number_range(&function["count"]);
                    range = if function.get("add").and_then(Value::as_bool).unwrap_or(false) {
                        (range.0 + min, range.1 + max)
                    } else {
                        (min, max)
                    };
                }
                "limit_count" => {
                    let limit = &function["limit"];
                    let (low, high) = match limit.as_f64() {
                        Some(number) => (number, number),
                        None => (
                            limit.get("min").map(|min| number_range(min).0).unwrap_or(f64::MIN),
                            limit.get("max").map(|max| number_range(max).1).unwrap_or(f64::MAX),
                        ),
                    };
                    range = (range.0.clamp(low, high), range.1.clamp(low, high));
                }
                _ => {}
            }
        }
    }
    range
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The game data from the cached 26.3 server jar (`scripts/server.sh fetch`), or None to skip.
    fn real() -> Option<&'static GameData> {
        static DATA: OnceLock<Option<GameData>> = OnceLock::new();
        DATA.get_or_init(|| {
            let jar = azaleajs_assets::server_data::server_jar_path(azalea::protocol::packets::VERSION_NAME);
            if !jar.is_file() {
                eprintln!("skipped: no cached server jar at {} (scripts/server.sh fetch)", jar.display());
                return None;
            }
            let bytes = std::fs::read(&jar).unwrap();
            let bundle = azaleajs_assets::server_data::extract_server_data(&bytes).expect("extract");
            Some(GameData::from_bundle(bundle).expect("load"))
        })
        .as_ref()
    }

    fn find<'a>(drops: &'a [Drop], item: &str) -> Option<&'a Drop> {
        drops.iter().find(|drop| drop.item == item)
    }

    // Recipes resolve with their tags expanded: a crafting table from any planks in the 2x2 grid, an iron pickaxe on a
    // table from iron ingots and sticks, iron ingots in a furnace from raw iron.
    #[test]
    fn recipes_resolve_from_the_jar() {
        let Some(data) = real() else { return };
        assert_eq!(data.version, azalea::protocol::packets::VERSION_NAME);
        let table = data.recipes_for("crafting_table");
        assert_eq!(table.len(), 1, "{table:?}");
        assert_eq!(table[0]["station"], "inventory");
        assert_eq!(table[0]["needs"][0]["count"], 4);
        let planks = table[0]["needs"][0]["items"].as_array().unwrap();
        assert!(planks.contains(&json!("oak_planks")) && planks.contains(&json!("crimson_planks")), "{planks:?}");

        let pickaxe = &data.recipes_for("iron_pickaxe")[0];
        assert_eq!(pickaxe["station"], "crafting_table");
        assert_eq!(pickaxe["pattern"], json!(["XXX", " # ", " # "]));
        let needs: HashMap<String, u64> = pickaxe["needs"]
            .as_array()
            .unwrap()
            .iter()
            .map(|need| (need["items"][0].as_str().unwrap().to_owned(), need["count"].as_u64().unwrap()))
            .collect();
        assert_eq!(needs.get("iron_ingot"), Some(&3), "{pickaxe}");
        assert_eq!(needs.get("stick"), Some(&2), "{pickaxe}");
        assert_eq!(pickaxe["ingredients"].as_array().unwrap().len(), 5);

        let oak = &data.recipes_for("oak_planks")[0];
        assert_eq!((oak["type"].as_str(), oak["result"]["count"].as_u64()), (Some("crafting_shapeless"), Some(4)));
        assert!(oak["ingredients"][0].as_array().unwrap().contains(&json!("stripped_oak_log")));

        let ingot = data.recipes_for("iron_ingot");
        let smelted =
            ingot.iter().find(|recipe| recipe["id"] == "iron_ingot_from_smelting_raw_iron").expect("smelting");
        assert_eq!((smelted["station"].as_str(), smelted["cookingTime"].as_u64()), (Some("furnace"), Some(200)));
        assert!(ingot.iter().any(|recipe| recipe["station"] == "blast_furnace"));
        assert!(data.recipes.len() > 1500, "{} recipes", data.recipes.len());
    }

    #[test]
    fn tags_advancements_and_ids() {
        let Some(data) = real() else { return };
        let logs = data.tag("item/logs").unwrap();
        assert!(
            logs.iter().any(|item| item == "oak_log") && logs.iter().any(|item| item == "crimson_stem"),
            "nested tags expand: {logs:?}"
        );
        assert!(data.tag("block/mineable/pickaxe").unwrap().iter().any(|block| block == "iron_ore"));
        assert!(data.query("tag", &json!({ "name": "#minecraft:planks" })).unwrap().as_array().unwrap().len() >= 10);
        assert_eq!(data.query("tag", &json!({ "name": "no_such_tag" })).unwrap(), Value::Null);

        let advancements = data.query("advancements", &json!({})).unwrap();
        let list = advancements.as_array().unwrap();
        assert!(list.len() > 50, "{} advancements", list.len());
        let stone = list.iter().find(|advancement| advancement["id"] == "story/mine_stone").unwrap();
        assert_eq!(stone["title"], "Stone Age");
        assert_eq!(stone["parent"], "story/root");
        assert_eq!(stone["criteria"]["get_stone"], "inventory_changed");
        assert!(list.iter().all(|advancement| !advancement["id"].as_str().unwrap().starts_with("recipes/")));
        let all = data.query("advancements", &json!({ "all": true })).unwrap();
        assert!(all.as_array().unwrap().len() > list.len());

        assert!(data.biomes.iter().any(|biome| biome == "plains"));
        assert!(data.structures.iter().any(|structure| structure == "village_plains"));
    }

    // Drops as an unenchanted player gets them: stone gives cobblestone (stone with silk touch, nothing by hand), iron ore
    // raw iron with a stone pickaxe, leaves sometimes a sapling and sticks (themselves with shears), wheat grown.
    #[test]
    fn block_and_entity_drops() {
        let Some(data) = real() else { return };
        let stone = data.block_drops("stone", Some("wooden_pickaxe"), false).unwrap();
        assert_eq!(stone, vec![Drop { item: "cobblestone".into(), min: 1.0, max: 1.0, chance: 1.0 }]);
        assert!(data.block_drops("stone", None, false).unwrap().is_empty(), "stone needs a pickaxe");
        assert_eq!(data.block_drops("stone", Some("iron_pickaxe"), true).unwrap()[0].item, "stone");
        assert_eq!(data.block_drops("iron_ore", Some("stone_pickaxe"), false).unwrap()[0].item, "raw_iron");
        assert!(data.block_drops("iron_ore", Some("wooden_pickaxe"), false).unwrap().is_empty());
        assert_eq!(data.block_drops("oak_log", None, false).unwrap()[0].item, "oak_log");

        let leaves = data.block_drops("oak_leaves", None, false).unwrap();
        let sapling = find(&leaves, "oak_sapling").expect("a sapling sometimes");
        assert!((sapling.chance - 0.05).abs() < 1e-6, "{leaves:?}");
        assert!(find(&leaves, "stick").is_some() && find(&leaves, "apple").is_some(), "{leaves:?}");
        assert!(find(&leaves, "oak_leaves").is_none());
        assert_eq!(data.block_drops("oak_leaves", Some("shears"), false).unwrap()[0].item, "oak_leaves");

        let wheat = data.block_drops("wheat", None, false).unwrap();
        assert!(find(&wheat, "wheat").is_some() && find(&wheat, "wheat_seeds").is_some(), "{wheat:?}");
        assert_eq!(data.block_drops("oak_door", None, false).unwrap().len(), 1);
        assert_eq!(data.block_drops("oak_wall_sign", None, false).unwrap()[0].item, "oak_sign");

        let zombie = data.query("entityDrops", &json!({ "entity": "zombie" })).unwrap();
        let flesh = zombie.as_array().unwrap().iter().find(|drop| drop["item"] == "rotten_flesh").unwrap();
        assert_eq!((flesh["min"].as_f64(), flesh["max"].as_f64()), (Some(0.0), Some(2.0)));
        assert!(zombie.as_array().unwrap().iter().any(|drop| drop["item"] == "iron_ingot"));
        let sheep = data.query("entityDrops", &json!({ "entity": "sheep" })).unwrap();
        assert!(sheep.as_array().unwrap().iter().any(|drop| drop["item"] == "white_wool"), "{sheep}");
        let cow = data.query("entityDrops", &json!({ "entity": "cow" })).unwrap();
        assert!(cow.as_array().unwrap().iter().any(|drop| drop["item"] == "beef"), "raw, not burning: {cow}");

        let sources = data.query("sourcesOf", &json!({ "item": "raw_iron" })).unwrap();
        assert!(sources["blocks"].as_array().unwrap().contains(&json!("iron_ore")), "{sources}");
        let cobble = data.query("sourcesOf", &json!({ "item": "cobblestone" })).unwrap();
        assert!(cobble["blocks"].as_array().unwrap().contains(&json!("stone")), "{cobble}");
        let ingot = data.query("sourcesOf", &json!({ "item": "iron_ingot" })).unwrap();
        assert!(ingot["recipes"].as_array().unwrap().contains(&json!("iron_ingot_from_smelting_raw_iron")), "{ingot}");
    }

    #[test]
    fn number_providers_and_counts() {
        assert_eq!(number_range(&json!(3)), (3.0, 3.0));
        assert_eq!(number_range(&json!({ "type": "minecraft:uniform", "min": 1, "max": 2 })), (1.0, 2.0));
        assert_eq!(number_range(&json!({ "min": 0, "max": 4 })), (0.0, 4.0));
        assert_eq!(number_range(&json!({ "type": "minecraft:binomial", "n": 3, "p": 0.5 })), (0.0, 3.0));
        let entry = json!({ "modifier": [{ "type": "minecraft:set_count", "count": { "type": "minecraft:uniform", "min": 4, "max": 5 } }] });
        assert_eq!(count_range(&entry), (4.0, 5.0));
        let single = json!({ "modifier": { "type": "minecraft:set_count", "count": 2 } });
        assert_eq!(count_range(&single), (2.0, 2.0));
        assert_eq!(tag_registry("worldgen/biome/is_forest"), "worldgen/biome");
        assert_eq!(tag_registry("item/planks"), "item");
        assert_eq!(tag_registry("block/mineable/pickaxe"), "block");
    }
}
