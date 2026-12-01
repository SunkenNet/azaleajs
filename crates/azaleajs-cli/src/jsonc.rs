//! One entry set in, or taken out of, a JSON or JSONC file as text: `{ "<section>": { "<name>": <value> } }`.
//!
//! The rest of the file is left byte for byte as it was: its key order, its indentation, its comments and trailing
//! commas. Every edit is checked by parsing the result and comparing it with what the change should give; an edit that
//! fails the check is not returned (a plain JSON file is then written out again whole, key order kept; a JSONC file is
//! refused, since writing it out would lose its comments).

use std::ops::Range;

use anyhow::{Context, Result, bail};
use serde_json::{Value, json};

/// The text with its comments blanked: the same length, the same line breaks.
fn without_comments(text: &str) -> String {
    #[derive(PartialEq)]
    enum In {
        Code,
        Text,
        Line,
        Block,
    }
    let bytes = text.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut state = In::Code;
    let mut at = 0;
    while at < bytes.len() {
        let byte = bytes[at];
        let next = bytes.get(at + 1).copied();
        match state {
            In::Code if byte == b'"' => {
                state = In::Text;
                out.push(byte);
            }
            In::Code if byte == b'/' && next == Some(b'/') => {
                state = In::Line;
                out.extend_from_slice(b"  ");
                at += 1;
            }
            In::Code if byte == b'/' && next == Some(b'*') => {
                state = In::Block;
                out.extend_from_slice(b"  ");
                at += 1;
            }
            In::Code => out.push(byte),
            In::Text if byte == b'\\' && next.is_some() => {
                out.push(byte);
                out.push(bytes[at + 1]);
                at += 1;
            }
            In::Text => {
                if byte == b'"' {
                    state = In::Code;
                }
                out.push(byte);
            }
            In::Line if byte == b'\n' => {
                state = In::Code;
                out.push(byte);
            }
            In::Block if byte == b'*' && next == Some(b'/') => {
                state = In::Code;
                out.extend_from_slice(b"  ");
                at += 1;
            }
            In::Line | In::Block => out.push(if byte == b'\n' || byte == b'\r' { byte } else { b' ' }),
        }
        at += 1;
    }
    // Only whole comments were blanked, and a comment ends at an ASCII byte, so no character was cut.
    String::from_utf8(out).unwrap_or_default()
}

/// A comma before a closing brace or bracket blanked too: what serde_json reads.
fn without_trailing_commas(clean: &str) -> String {
    let mut bytes = clean.as_bytes().to_vec();
    let mut at = 0;
    while at < bytes.len() {
        match bytes[at] {
            b'"' => at = string_end(&bytes, at).unwrap_or(bytes.len()),
            b',' => {
                if matches!(bytes.get(skip(&bytes, at + 1)), Some(b'}' | b']')) {
                    bytes[at] = b' ';
                }
                at += 1;
            }
            _ => at += 1,
        }
    }
    String::from_utf8(bytes).unwrap_or_default()
}

/// The file's value; a blank file is an empty object.
pub fn parse(text: &str) -> Result<Value> {
    if text.trim().is_empty() {
        return Ok(json!({}));
    }
    Ok(serde_json::from_str(&without_trailing_commas(&without_comments(text)))?)
}

fn skip(bytes: &[u8], mut at: usize) -> usize {
    while bytes.get(at).is_some_and(u8::is_ascii_whitespace) {
        at += 1;
    }
    at
}

/// The index after the string whose opening quote is at `at`.
fn string_end(bytes: &[u8], at: usize) -> Option<usize> {
    let mut at = at + 1;
    loop {
        match bytes.get(at)? {
            b'"' => return Some(at + 1),
            b'\\' => at += 2,
            _ => at += 1,
        }
    }
}

/// The index after the value that starts at `at`.
fn value_end(bytes: &[u8], at: usize) -> Option<usize> {
    match bytes.get(at)? {
        b'"' => string_end(bytes, at),
        b'{' | b'[' => {
            let mut depth = 0usize;
            let mut at = at;
            loop {
                match bytes.get(at)? {
                    b'"' => {
                        at = string_end(bytes, at)?;
                        continue;
                    }
                    b'{' | b'[' => depth += 1,
                    b'}' | b']' => {
                        depth -= 1;
                        if depth == 0 {
                            return Some(at + 1);
                        }
                    }
                    _ => {}
                }
                at += 1;
            }
        }
        _ => {
            let mut end = at;
            while bytes.get(end).is_some_and(|byte| !byte.is_ascii_whitespace() && !matches!(byte, b',' | b'}' | b']'))
            {
                end += 1;
            }
            (end > at).then_some(end)
        }
    }
}

struct Member {
    key: String,
    /// Where its key's quote is.
    start: usize,
    value: Range<usize>,
    /// The comma after it, when it has one.
    comma: Option<usize>,
}

struct Object {
    open: usize,
    close: usize,
    members: Vec<Member>,
}

/// The members of the object whose brace is at `open`, in comment-free text.
fn object(clean: &str, open: usize) -> Option<Object> {
    let bytes = clean.as_bytes();
    if bytes.get(open) != Some(&b'{') {
        return None;
    }
    let mut members = Vec::new();
    let mut at = skip(bytes, open + 1);
    loop {
        if bytes.get(at)? == &b'}' {
            return Some(Object { open, close: at, members });
        }
        let key_end = string_end(bytes, at).filter(|_| bytes[at] == b'"')?;
        let key: String = serde_json::from_str(&clean[at..key_end]).ok()?;
        let colon = skip(bytes, key_end);
        if bytes.get(colon)? != &b':' {
            return None;
        }
        let value_start = skip(bytes, colon + 1);
        let value_stop = value_end(bytes, value_start)?;
        let after = skip(bytes, value_stop);
        let comma = (bytes.get(after)? == &b',').then_some(after);
        members.push(Member { key, start: at, value: value_start..value_stop, comma });
        at = match comma {
            Some(comma) => skip(bytes, comma + 1),
            None if bytes[after] == b'}' => after,
            None => return None,
        };
    }
}

fn line_start(text: &str, at: usize) -> usize {
    text[..at].rfind('\n').map_or(0, |newline| newline + 1)
}

/// The blanks the line holding `at` starts with.
fn line_indent(text: &str, at: usize) -> &str {
    let line = &text[line_start(text, at)..at];
    &line[..line.len() - line.trim_start().len()]
}

/// What the file indents a level with: the blanks before its first indented line, else two spaces.
fn indent_unit(text: &str) -> String {
    for line in text.lines() {
        let blanks = &line[..line.len() - line.trim_start().len()];
        if !blanks.is_empty() && blanks.len() < line.len() {
            return if blanks.starts_with('\t') { "\t".to_owned() } else { " ".repeat(blanks.len().min(8)) };
        }
    }
    "  ".to_owned()
}

struct Shape<'a> {
    unit: String,
    newline: &'a str,
}

impl Shape<'_> {
    fn of(text: &str) -> Shape<'static> {
        Shape { unit: indent_unit(text), newline: if text.contains("\r\n") { "\r\n" } else { "\n" } }
    }

    /// The value written over several lines, the lines after the first behind `indent`.
    fn render(&self, value: &Value, indent: &str) -> String {
        let mut out = Vec::new();
        let formatter = serde_json::ser::PrettyFormatter::with_indent(self.unit.as_bytes());
        let mut serializer = serde_json::Serializer::with_formatter(&mut out, formatter);
        if serde::Serialize::serialize(value, &mut serializer).is_err() {
            return value.to_string();
        }
        String::from_utf8(out).unwrap_or_default().replace('\n', &format!("{}{indent}", self.newline))
    }

    fn whole(&self, value: &Value) -> String {
        format!("{}{}", self.render(value, ""), self.newline)
    }

    /// The text with `key: value` added as the object's last member.
    fn insert(&self, text: &str, object: &Object, key: &str, value: &Value) -> String {
        let key = Value::from(key).to_string();
        let last = object.members.last();
        let trailing = last.is_some_and(|member| member.comma.is_some());
        let close_line = line_start(text, object.close);
        let mut out = text.to_owned();
        if object.open < close_line && text[close_line..object.close].trim().is_empty() {
            // The closing brace has a line of its own: a line before it.
            let outer = &text[close_line..object.close];
            let indent = match object.members.first() {
                Some(first) if text[line_start(text, first.start)..first.start].trim().is_empty() => {
                    line_indent(text, first.start).to_owned()
                }
                _ => format!("{outer}{}", self.unit),
            };
            let comma = if trailing { "," } else { "" };
            out.insert_str(
                close_line,
                &format!("{indent}{key}: {}{comma}{}", self.render(value, &indent), self.newline),
            );
            if let Some(last) = last.filter(|_| !trailing) {
                out.insert(last.value.end, ',');
            }
        } else if let Some(last) = last {
            match last.comma {
                Some(comma) => out.insert_str(comma + 1, &format!(" {key}: {value},")),
                None => out.insert_str(last.value.end, &format!(", {key}: {value}")),
            }
        } else {
            let outer = line_indent(text, object.open);
            let indent = format!("{outer}{}", self.unit);
            let inside = format!("{0}{indent}{key}: {1}{0}{outer}", self.newline, self.render(value, &indent));
            out.replace_range(object.open + 1..object.close, &inside);
        }
        out
    }
}

fn set_in_text(text: &str, section: &str, name: &str, value: &Value) -> Option<String> {
    let clean = without_comments(text);
    let root = object(&clean, skip(clean.as_bytes(), 0))?;
    let shape = Shape::of(text);
    let Some(member) = root.members.iter().find(|member| member.key == section) else {
        return Some(shape.insert(text, &root, section, &json!({ name: value })));
    };
    let inner = object(&clean, member.value.start)?;
    Some(match inner.members.iter().find(|member| member.key == name) {
        Some(existing) => {
            let rendered = shape.render(value, line_indent(text, existing.start));
            format!("{}{rendered}{}", &text[..existing.value.start], &text[existing.value.end..])
        }
        None => shape.insert(text, &inner, name, value),
    })
}

fn remove_in_text(text: &str, section: &str, name: &str) -> Option<String> {
    let clean = without_comments(text);
    let root = object(&clean, skip(clean.as_bytes(), 0))?;
    let member = root.members.iter().find(|member| member.key == section)?;
    let inner = object(&clean, member.value.start)?;
    let index = inner.members.iter().position(|member| member.key == name)?;
    let member = &inner.members[index];
    let mut start = member.start;
    let mut end = member.comma.map_or(member.value.end, |comma| comma + 1);
    // The last member gone, the one before it must not be left with a comma it did not have a use for before.
    let mut stray = if member.comma.is_none() && index > 0 { inner.members[index - 1].comma } else { None };
    let line = line_start(text, start);
    let line_end = clean[end..].find('\n').map_or(clean.len(), |newline| end + newline + 1);
    // Alone on its lines (a comment after it on the line goes with it): the lines go.
    if text[line..start].trim().is_empty() && clean[end..line_end].trim().is_empty() {
        start = line;
        end = line_end;
    } else if let Some(comma) = stray.filter(|comma| clean[comma + 1..start].trim().is_empty()) {
        start = comma;
        stray = None;
    }
    let mut out = format!("{}{}", &text[..start], &text[end..]);
    if let Some(stray) = stray {
        out.remove(stray);
    }
    Some(out)
}

fn not_jsonc(error: anyhow::Error) -> anyhow::Error {
    error.context("it is not JSON, nor JSON with comments")
}

/// The text with `section.name` set to `value`.
pub fn set(text: &str, section: &str, name: &str, value: &Value) -> Result<String> {
    let mut wanted = parse(text).map_err(not_jsonc)?;
    let root = wanted.as_object_mut().context("its top level is not an object")?;
    let entries = root.entry(section).or_insert_with(|| json!({}));
    entries
        .as_object_mut()
        .with_context(|| format!("its \"{section}\" is not an object"))?
        .insert(name.to_owned(), value.clone());
    let shape = Shape::of(text);
    if text.trim().is_empty() {
        return Ok(shape.whole(&wanted));
    }
    if let Some(edited) = set_in_text(text, section, name, value)
        && parse(&edited).ok().as_ref() == Some(&wanted)
    {
        return Ok(edited);
    }
    if serde_json::from_str::<Value>(text).is_ok() {
        return Ok(shape.whole(&wanted));
    }
    bail!("the entry could not be placed without disturbing the rest of the file")
}

/// The text without `section.name`; None when it has no such entry.
pub fn remove(text: &str, section: &str, name: &str) -> Result<Option<String>> {
    let mut wanted = parse(text).map_err(not_jsonc)?;
    let entries = wanted.get_mut(section).and_then(Value::as_object_mut);
    if entries.and_then(|entries| entries.shift_remove(name)).is_none() {
        return Ok(None);
    }
    if let Some(edited) = remove_in_text(text, section, name)
        && parse(&edited).ok().as_ref() == Some(&wanted)
    {
        return Ok(Some(edited));
    }
    if serde_json::from_str::<Value>(text).is_ok() {
        return Ok(Some(Shape::of(text).whole(&wanted)));
    }
    bail!("the entry could not be taken out without disturbing the rest of the file")
}

#[cfg(test)]
mod tests {
    use super::*;

    const COMMENTED: &str = r#"// my opencode setup
{
  "$schema": "https://opencode.ai/config.json", // keep
  /* servers
     I use */
  "mcp": {
    "other": { "type": "local", "command": ["x", "// not a comment"] } // mine
  },
  "theme": "dark"
}
"#;

    fn entry() -> Value {
        json!({ "type": "local", "command": ["/bin/azaleajs", "mcp"], "enabled": true })
    }

    #[test]
    fn an_entry_goes_in_beside_the_comments_and_comes_out_leaving_the_file_as_it_was() {
        let set_once = set(COMMENTED, "mcp", "azaleajs", &entry()).unwrap();
        assert!(set_once.starts_with("// my opencode setup\n{\n"), "{set_once}");
        assert!(
            set_once.contains(
                "\"command\": [\"x\", \"// not a comment\"] }, // mine\n    \"azaleajs\": {\n      \"type\": \"local\",\n      \"command\": [\n        \"/bin/azaleajs\",\n        \"mcp\"\n      ],\n      \"enabled\": true\n    }\n  },\n"
            ),
            "{set_once}"
        );
        let parsed = parse(&set_once).unwrap();
        assert_eq!(parsed["mcp"]["azaleajs"], entry());
        let keys: Vec<&String> = parsed.as_object().unwrap().keys().collect();
        assert_eq!(keys, ["$schema", "mcp", "theme"]);
        // Again: nothing moves. Another value: only the value changes.
        assert_eq!(set(&set_once, "mcp", "azaleajs", &entry()).unwrap(), set_once);
        let changed = set(&set_once, "mcp", "azaleajs", &json!({ "enabled": false })).unwrap();
        assert!(changed.contains("    \"azaleajs\": {\n      \"enabled\": false\n    }\n  },"), "{changed}");
        assert_eq!(remove(&set_once, "mcp", "azaleajs").unwrap().as_deref(), Some(COMMENTED));
        assert_eq!(remove(COMMENTED, "mcp", "azaleajs").unwrap(), None);
    }

    #[test]
    fn a_missing_section_is_added_last_and_trailing_commas_are_kept() {
        let text = "{\n\t\"a\": 1, // one\n\t\"b\": [1, 2,],\n}\n";
        let edited = set(text, "mcpServers", "azaleajs", &json!({ "command": "x" })).unwrap();
        assert_eq!(
            edited,
            "{\n\t\"a\": 1, // one\n\t\"b\": [1, 2,],\n\t\"mcpServers\": {\n\t\t\"azaleajs\": {\n\t\t\t\"command\": \"x\"\n\t\t}\n\t},\n}\n"
        );
        let removed = remove(&edited, "mcpServers", "azaleajs").unwrap().unwrap();
        assert_eq!(parse(&removed).unwrap(), json!({ "a": 1, "b": [1, 2], "mcpServers": {} }));
    }

    #[test]
    fn objects_on_one_line_and_empty_files() {
        assert_eq!(
            set("{}", "mcpServers", "azaleajs", &json!(1)).unwrap(),
            "{\n  \"mcpServers\": {\n    \"azaleajs\": 1\n  }\n}"
        );
        assert_eq!(
            set("{ \"mcpServers\": { \"a\": 1 } }\n", "mcpServers", "azaleajs", &json!({ "b": [2] })).unwrap(),
            "{ \"mcpServers\": { \"a\": 1, \"azaleajs\": {\"b\":[2]} } }\n"
        );
        assert_eq!(
            remove("{ \"mcpServers\": { \"a\": 1, \"azaleajs\": 2 } }\n", "mcpServers", "azaleajs").unwrap().unwrap(),
            "{ \"mcpServers\": { \"a\": 1 } }\n"
        );
        assert_eq!(
            remove("{ \"mcpServers\": { \"azaleajs\": 2, \"a\": 1 } }\n", "mcpServers", "azaleajs").unwrap().unwrap(),
            "{ \"mcpServers\": {  \"a\": 1 } }\n"
        );
        assert_eq!(set("", "mcp", "azaleajs", &json!(1)).unwrap(), "{\n  \"mcp\": {\n    \"azaleajs\": 1\n  }\n}\n");
        let windows = set("{\r\n  \"mcp\": {\r\n  }\r\n}\r\n", "mcp", "azaleajs", &json!([1])).unwrap();
        assert_eq!(windows, "{\r\n  \"mcp\": {\r\n    \"azaleajs\": [\r\n      1\r\n    ]\r\n  }\r\n}\r\n");
    }

    #[test]
    fn what_cannot_be_edited_safely_is_refused() {
        assert!(set("{ \"mcp\": ", "mcp", "azaleajs", &json!(1)).is_err());
        assert!(set("[1]", "mcp", "azaleajs", &json!(1)).is_err());
        assert!(set("{ \"mcp\": 3 }", "mcp", "azaleajs", &json!(1)).is_err());
        assert!(remove("not json", "mcp", "azaleajs").is_err());
    }
}
