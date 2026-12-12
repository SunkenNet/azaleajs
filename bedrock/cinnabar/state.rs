// Included in Cinnabar's developer-control snapshot. All values are read-only.
{
    snapshot["player_id"] = json!(stream.map(|stream| stream.local_player_runtime_id()));
    if let Some(player) = world.get_resource::<client_state::PlayerRuntime>() {
        snapshot["game_mode"] = json!(player.facts.player_game_mode().map(|mode| format!("{mode:?}").to_lowercase()));
        snapshot["food"] = json!(player.facts.hunger().map(|food| food.current() / food.scale()));
    }
    snapshot["held_slot"] = json!(world.get_resource::<client_state::PlayerRuntime>()
        .and_then(|player| player.selected_hotbar_slot()));
    snapshot["messages"] = json!(world.get_resource::<UiRuntimeResource>().map(|ui| {
        ui.chat().messages().iter().rev().take(64).rev().map(|row| json!({
            "sequence": row.fifo_sequence,
            "time": row.received_millis,
            "source": row.source.as_deref(),
            "message": row.message.as_ref(),
            "kind": format!("{:?}", row.kind),
        })).collect::<Vec<_>>()
    }));
    if let Some(system) = world.get_resource::<render_scene::ParticleSimulation>() {
        snapshot["particles"] = json!({
            "frame": snapshot["frame_count"],
            "live": system.live_particles(),
            "dropped": system.dropped_spawns,
            "emitters": system.azaleajs_emitters(),
            "instances": world.get_resource::<render_scene::ParticleGpuFrame>()
                .map(|frame| frame.instance_count()),
        });
    }
}
