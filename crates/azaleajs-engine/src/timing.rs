//! How long azalea's schedules run: a system first and last in `Update` and in `GameTick` records the time between
//! them into the engine stats (the ECS lock is held for that long, so everything else waits that long).

use std::sync::Arc;
use std::time::Instant;

use azalea::app::{App, First, Last};
use azalea::core::tick::GameTick;
use azalea::ecs::prelude::*;

use crate::stats::Stats;

#[derive(Resource)]
struct Timing {
    stats: Arc<Stats>,
    update_started: Option<Instant>,
    tick_started: Option<Instant>,
}

fn update_start(mut timing: ResMut<Timing>) {
    timing.update_started = Some(Instant::now());
}

fn update_end(mut timing: ResMut<Timing>) {
    if let Some(started) = timing.update_started.take() {
        let micros = started.elapsed().as_micros() as u64;
        timing.stats.update_time.record_micros(micros);
        crate::diag::UPDATE_MAX_US.fetch_max(micros, std::sync::atomic::Ordering::Relaxed);
    }
}

fn tick_start(mut timing: ResMut<Timing>) {
    timing.tick_started = Some(Instant::now());
}

fn tick_end(mut timing: ResMut<Timing>) {
    if let Some(started) = timing.tick_started.take() {
        let micros = started.elapsed().as_micros() as u64;
        timing.stats.tick_time.record_micros(micros);
        crate::diag::TICK_MAX_US.fetch_max(micros, std::sync::atomic::Ordering::Relaxed);
    }
}

pub fn add_schedule_timing(app: &mut App, stats: Arc<Stats>) {
    app.insert_resource(Timing { stats, update_started: None, tick_started: None });
    app.add_systems(First, update_start);
    app.add_systems(Last, update_end);
    app.add_systems(GameTick, tick_start.before(azalea::physics::PhysicsSystems));
    app.add_systems(GameTick, tick_end.after(azalea::physics::PhysicsSystems));
}
