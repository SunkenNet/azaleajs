# For function_calls.case: runs as each entity and returns its new score.
scoreboard players add @s gt_fn 1
return run scoreboard players get @s gt_fn
