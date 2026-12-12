// Included in Cinnabar's particle system by the local development build.
impl ParticleSystem {
    pub fn azaleajs_emitters(&self) -> Vec<serde_json::Value> {
        self.emitters.iter().map(|emitter| {
            serde_json::json!({
                "id": emitter.id,
                "effect": &*emitter.def.identifier,
                "position": emitter.pos,
                "age": emitter.age,
                "count": emitter.particles.len(),
                "sample": (0..emitter.particles.len().min(4))
                    .map(|index| emitter.world_position(index)).collect::<Vec<_>>(),
            })
        }).collect()
    }
}
