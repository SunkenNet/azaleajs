# Macro for selector_volume.case: is an entity tagged gt_svol in the 2x2x2 volume at the absolute corner x y z?
$return run execute if entity @e[tag=gt_svol,x=$(x),y=$(y),z=$(z),dx=1,dy=1,dz=1]
