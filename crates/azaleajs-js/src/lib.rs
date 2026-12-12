//! The JavaScript side of azaleajs: QuickJS runtime threads, the module loader with the bundled scripts, the
//! TypeScript stripper, the run report, the join schedule (ramps), the curve and the clocks of a sprinted run.

mod backend;
pub use azaleajs_bedrock as bedrock;
pub mod clock;
pub mod curve;
pub mod host;
pub mod modules;
pub mod ramp;
pub mod report;
pub mod run;
pub mod ts;

pub use host::{Connection, Host, HostConfig, LogLine, RtMsg, Shared};
pub use report::Report;
