# For function_calls.case: calls itself until the depth score reaches 10.
scoreboard players add gt_depth gt_fn 1
execute if score gt_depth gt_fn matches ..9 run function gametest:commands/recursive
