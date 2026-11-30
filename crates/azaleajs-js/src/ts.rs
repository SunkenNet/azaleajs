//! TypeScript to JavaScript when a module loads: types are stripped with oxc, nothing else is lowered (QuickJS
//! runs modern JavaScript).

use std::path::Path;

use anyhow::{Result, anyhow};
use oxc_allocator::Allocator;
use oxc_ast::ast::Program;
use oxc_codegen::Codegen;
use oxc_parser::Parser;
use oxc_semantic::SemanticBuilder;
use oxc_span::SourceType;
use oxc_transformer::{TransformOptions, Transformer};

/// Whether a module path is TypeScript.
pub fn is_typescript(path: &str) -> bool {
    path.ends_with(".ts") || path.ends_with(".mts") || path.ends_with(".cts")
}

/// Strips the types from a TypeScript module.
pub fn strip_types(path: &str, source: &str) -> Result<String> {
    let allocator = Allocator::default();
    let mut program = parse(&allocator, path, source)?;
    let semantic = SemanticBuilder::new().with_enum_eval(true).build(&program);
    let scoping = semantic.semantic.into_scoping();
    let options = TransformOptions::default();
    let transformed = Transformer::new(&allocator, Path::new(path), &options).build_with_scoping(scoping, &mut program);
    if !transformed.diagnostics.is_empty() {
        let mut message = format!("{path}: TypeScript did not transform:");
        for error in transformed.diagnostics.iter().take(5) {
            message.push('\n');
            message.push_str(&format!("{error:?}"));
        }
        return Err(anyhow!(message));
    }
    Ok(Codegen::new().build(&program).code)
}

fn source_type(path: &str) -> SourceType {
    SourceType::from_path(Path::new(path)).unwrap_or_else(|_| SourceType::ts()).with_module(true)
}

fn parse<'a>(allocator: &'a Allocator, path: &str, source: &'a str) -> Result<Program<'a>> {
    let parsed = Parser::new(allocator, source, source_type(path)).parse();
    if !parsed.diagnostics.is_empty() {
        let mut message = format!("{path}: TypeScript did not parse:");
        for error in parsed.diagnostics.iter().take(5) {
            message.push('\n');
            message.push_str(&format!("{error}"));
        }
        return Err(anyhow!(message));
    }
    Ok(parsed.program)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn strips_types_and_keeps_code() {
        let source = r#"
            interface Point { x: number; y: number }
            type Name = string;
            export function add(a: number, b: number): number { return a + b; }
            export class Bot<T> { private name: Name; constructor(name: Name) { this.name = name; } hello(): string { return `hi ${this.name}`; } }
            enum Mode { Idle, Busy }
            export const mode: Mode = Mode.Busy;
            const p = { x: 1, y: 2 } as Point;
            export default p.x satisfies number;
        "#;
        let out = strip_types("test.ts", source).unwrap();
        assert!(!out.contains("interface"));
        assert!(!out.contains(": number"));
        assert!(out.contains("function add(a, b)"));
        assert!(out.contains("Mode"));
    }

    #[test]
    fn type_only_imports_are_dropped() {
        let source = "import type { Blackboard } from 'azaleajs:goap';\nexport function f(bb: Blackboard): number { return bb.fact('x'); }\n";
        let out = strip_types("script.ts", source).unwrap();
        assert!(!out.contains("azaleajs:goap"), "{out}");
    }

    #[test]
    fn reports_syntax_errors() {
        assert!(strip_types("bad.ts", "export const = ;").is_err());
    }
}
