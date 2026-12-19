//go:build render

package render

import (
	"unsafe"

	"azaleajs/internal/render/mesh"
	"azaleajs/internal/render/shaders"
	"azaleajs/internal/render/vk"
)

type hizCompute struct {
	g             *gpu
	copyLayout    vk.DescriptorSetLayout
	reduceLayout  vk.DescriptorSetLayout
	copyPipeLay   vk.PipelineLayout
	reducePipeLay vk.PipelineLayout
	copyPipe      vk.Pipeline
	reducePipe    vk.Pipeline
	pool          vk.DescriptorPool
	copySets      []vk.DescriptorSet
	reduceSets    [][]vk.DescriptorSet
}

func newHiZCompute(g *gpu, t *targets) *hizCompute {
	h := &hizCompute{g: g}
	h.copyLayout = setLayout(g,
		binding(0, vk.DescriptorTypeSampledImage, vk.ShaderStageCompute),
		binding(1, vk.DescriptorTypeStorageImage, vk.ShaderStageCompute))
	h.reduceLayout = setLayout(g,
		binding(0, vk.DescriptorTypeStorageImage, vk.ShaderStageCompute),
		binding(1, vk.DescriptorTypeStorageImage, vk.ShaderStageCompute))
	h.copyPipeLay = pipelineLayout(g, []vk.DescriptorSetLayout{h.copyLayout}, nil)
	h.reducePipeLay = pipelineLayout(g, []vk.DescriptorSetLayout{h.reduceLayout}, nil)
	h.copyPipe = createComputePipeline(g, shaders.HiZCopy, h.copyPipeLay)
	h.reducePipe = createComputePipeline(g, shaders.HiZReduce, h.reducePipeLay)
	h.recreate(t)
	return h
}

func (h *hizCompute) recreate(t *targets) {
	g := h.g
	if h.pool != 0 {
		vk.DestroyDescriptorPool(g.device, h.pool)
	}
	images := uint32(t.count())
	mips := t.pyramids[0].img.mips
	sets := images * mips
	h.pool = descriptorPool(g, sets,
		vk.DescriptorPoolSize{Type: vk.DescriptorTypeSampledImage, DescriptorCount: images},
		vk.DescriptorPoolSize{Type: vk.DescriptorTypeStorageImage, DescriptorCount: 2 * sets})
	h.copySets = allocateSets(g, h.pool, h.copyLayout, int(images))
	h.reduceSets = make([][]vk.DescriptorSet, images)
	for i := range int(images) {
		p := t.pyramids[i]
		vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{
			writeImage(h.copySets[i], 0, vk.DescriptorTypeSampledImage, 0, t.depth[i].view, vk.ImageLayoutShaderReadOnlyOptimal),
			writeImage(h.copySets[i], 1, vk.DescriptorTypeStorageImage, 0, p.mipViews[0], vk.ImageLayoutGeneral),
		})
		if mips > 1 {
			h.reduceSets[i] = allocateSets(g, h.pool, h.reduceLayout, int(mips-1))
		}
		for level := uint32(1); level < mips; level++ {
			set := h.reduceSets[i][level-1]
			vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{
				writeImage(set, 0, vk.DescriptorTypeStorageImage, 0, p.mipViews[level-1], vk.ImageLayoutGeneral),
				writeImage(set, 1, vk.DescriptorTypeStorageImage, 0, p.mipViews[level], vk.ImageLayoutGeneral),
			})
		}
	}
}

func (h *hizCompute) dispatch(f *frame) {
	t := f.r.targets
	p := t.pyramids[f.image]
	cmd := f.cmd
	img := p.img.handle
	mips := p.img.mips
	computeBarrier := func(base, count, oldLayout, newLayout, src, dst uint32) {
		vk.CmdPipelineBarrier(cmd, vk.PipelineStageComputeShader, vk.PipelineStageComputeShader, vk.DependencyByRegion, nil, []vk.ImageMemoryBarrier{{
			SType: vk.StructureTypeImageMemoryBarrier, SrcAccessMask: src, DstAccessMask: dst, OldLayout: oldLayout, NewLayout: newLayout,
			SrcQueueFamilyIndex: vk.QueueFamilyIgnored, DstQueueFamilyIndex: vk.QueueFamilyIgnored, Image: img,
			SubresourceRange: vk.ImageSubresourceRange{AspectMask: vk.ImageAspectColor, BaseMipLevel: base, LevelCount: count, LayerCount: 1},
		}})
	}
	computeBarrier(0, mips, vk.ImageLayoutUndefined, vk.ImageLayoutGeneral, 0, vk.AccessShaderWrite)
	vk.CmdBindPipeline(cmd, vk.PipelineBindPointCompute, h.copyPipe)
	vk.CmdBindDescriptorSets(cmd, vk.PipelineBindPointCompute, h.copyPipeLay, 0, []vk.DescriptorSet{h.copySets[f.image]})
	vk.CmdDispatch(cmd, max((t.extent.Width+7)/8, 1), max((t.extent.Height+7)/8, 1), 1)
	computeBarrier(0, 1, vk.ImageLayoutGeneral, vk.ImageLayoutGeneral, vk.AccessShaderWrite, vk.AccessShaderRead)

	vk.CmdBindPipeline(cmd, vk.PipelineBindPointCompute, h.reducePipe)
	w, hgt := max(t.extent.Width/2, 1), max(t.extent.Height/2, 1)
	for level := uint32(1); level < mips; level++ {
		computeBarrier(level-1, 1, vk.ImageLayoutGeneral, vk.ImageLayoutGeneral, vk.AccessShaderWrite, vk.AccessShaderRead)
		vk.CmdBindDescriptorSets(cmd, vk.PipelineBindPointCompute, h.reducePipeLay, 0, []vk.DescriptorSet{h.reduceSets[f.image][level-1]})
		vk.CmdDispatch(cmd, max((w+7)/8, 1), max((hgt+7)/8, 1), 1)
		w, hgt = max(w/2, 1), max(hgt/2, 1)
	}
	computeBarrier(0, mips, vk.ImageLayoutGeneral, vk.ImageLayoutShaderReadOnlyOptimal, vk.AccessShaderWrite|vk.AccessShaderRead, vk.AccessShaderRead)
}

func (h *hizCompute) destroy() {
	g := h.g
	vk.DestroyDescriptorPool(g.device, h.pool)
	vk.DestroyPipeline(g.device, h.copyPipe)
	vk.DestroyPipeline(g.device, h.reducePipe)
	vk.DestroyPipelineLayout(g.device, h.copyPipeLay)
	vk.DestroyPipelineLayout(g.device, h.reducePipeLay)
	vk.DestroyDescriptorSetLayout(g.device, h.copyLayout)
	vk.DestroyDescriptorSetLayout(g.device, h.reduceLayout)
}

// visibilityBuffers hold one depth per section around the camera: written by the visibility shader, copied to a host
// buffer, and read back once the frame slot comes round again.
type visibilityBuffers struct {
	g         *gpu
	radius    int32
	height    int32
	count     int
	outputs   [framesInFlight]*buffer
	readbacks [framesInFlight]*buffer
}

func newVisibilityBuffers(g *gpu, radius, height int32) *visibilityBuffers {
	side := int(radius*2 + 1)
	v := &visibilityBuffers{g: g, radius: radius, height: height, count: side * side * int(height)}
	size := uint64(v.count * 4)
	for i := range framesInFlight {
		v.outputs[i] = g.mustBuffer(size, vk.BufferUsageStorageBuffer|vk.BufferUsageTransferSrc|vk.BufferUsageTransferDst, false)
		v.readbacks[i] = g.mustBuffer(size, vk.BufferUsageTransferDst, true)
		clear(v.readbacks[i].bytes())
	}
	if err := g.submitNow(func(cmd vk.CommandBuffer) {
		for _, out := range v.outputs {
			vk.CmdFillBuffer(cmd, out.handle, 0, vk.WholeSize, 0)
		}
	}); err != nil {
		logf("clearing the visibility buffers: %v", err)
	}
	return v
}

func (v *visibilityBuffers) snapshot(slot int, cx, cz, minY int32) mesh.VisibilitySnapshot {
	data := make([]float32, v.count)
	copy(data, unsafe.Slice((*float32)(v.readbacks[slot].mem.mapped), v.count))
	return mesh.VisibilitySnapshot{Radius: v.radius, Height: v.height, Data: data, CX: cx, CZ: cz, MinY: minY / 16}
}

func (v *visibilityBuffers) destroy() {
	for i := range framesInFlight {
		v.g.destroyBuffer(v.outputs[i])
		v.g.destroyBuffer(v.readbacks[i])
	}
}

type visibilityCompute struct {
	g           *gpu
	frameLayout vk.DescriptorSetLayout
	imageLayout vk.DescriptorSetLayout
	pipeLayout  vk.PipelineLayout
	pipeline    vk.Pipeline
	framePool   vk.DescriptorPool
	frameSets   []vk.DescriptorSet
	imagePool   vk.DescriptorPool
	imageSets   []vk.DescriptorSet
	uniforms    [framesInFlight]*buffer
}

func newVisibilityCompute(g *gpu, t *targets, uniforms [framesInFlight]*buffer) *visibilityCompute {
	v := &visibilityCompute{g: g, uniforms: uniforms}
	v.frameLayout, v.framePool, v.frameSets = descriptorSets(g, framesInFlight,
		binding(0, vk.DescriptorTypeStorageBuffer, vk.ShaderStageCompute),
		binding(1, vk.DescriptorTypeUniformBuffer, vk.ShaderStageCompute))
	v.imageLayout = setLayout(g, binding(0, vk.DescriptorTypeCombinedImageSampler, vk.ShaderStageCompute))
	v.pipeLayout = pipelineLayout(g, []vk.DescriptorSetLayout{v.frameLayout, v.imageLayout}, nil)
	v.pipeline = createComputePipeline(g, shaders.Visibility, v.pipeLayout)
	for i, set := range v.frameSets {
		vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{writeBuffer(set, 1, vk.DescriptorTypeUniformBuffer, uniforms[i])})
	}
	v.writeImages(t)
	return v
}

func (v *visibilityCompute) writeOutputs(b *visibilityBuffers) {
	for i, set := range v.frameSets {
		vk.UpdateDescriptorSets(v.g.device, []vk.WriteDescriptorSet{writeBuffer(set, 0, vk.DescriptorTypeStorageBuffer, b.outputs[i])})
	}
}

func (v *visibilityCompute) writeImages(t *targets) {
	g := v.g
	if v.imagePool != 0 {
		vk.DestroyDescriptorPool(g.device, v.imagePool)
	}
	n := uint32(t.count())
	v.imagePool = descriptorPool(g, n, vk.DescriptorPoolSize{Type: vk.DescriptorTypeCombinedImageSampler, DescriptorCount: n})
	v.imageSets = allocateSets(g, v.imagePool, v.imageLayout, int(n))
	for i, set := range v.imageSets {
		p := t.pyramids[i]
		vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{
			writeImage(set, 0, vk.DescriptorTypeCombinedImageSampler, p.sampler, p.img.view, vk.ImageLayoutShaderReadOnlyOptimal),
		})
	}
}

func (v *visibilityCompute) dispatch(f *frame, b *visibilityBuffers) {
	side := uint32(b.radius*2 + 1)
	height := uint32(b.height)
	vk.CmdBindPipeline(f.cmd, vk.PipelineBindPointCompute, v.pipeline)
	vk.CmdBindDescriptorSets(f.cmd, vk.PipelineBindPointCompute, v.pipeLayout, 0, []vk.DescriptorSet{v.frameSets[f.slot], v.imageSets[f.image]})
	vk.CmdDispatch(f.cmd, (side+7)/8, (height+7)/8, (side+3)/4)
	bufferBarrier(f.cmd, []vk.Buffer{b.outputs[f.slot].handle}, vk.AccessShaderWrite, vk.AccessTransferRead,
		vk.PipelineStageComputeShader, vk.PipelineStageTransfer)
	vk.CmdCopyBuffer(f.cmd, b.outputs[f.slot].handle, b.readbacks[f.slot].handle, []vk.BufferCopy{{Size: uint64(b.count * 4)}})
}

func (v *visibilityCompute) destroy() {
	g := v.g
	vk.DestroyDescriptorPool(g.device, v.framePool)
	vk.DestroyDescriptorPool(g.device, v.imagePool)
	vk.DestroyPipeline(g.device, v.pipeline)
	vk.DestroyPipelineLayout(g.device, v.pipeLayout)
	vk.DestroyDescriptorSetLayout(g.device, v.frameLayout)
	vk.DestroyDescriptorSetLayout(g.device, v.imageLayout)
}

// aabbRenderer draws the outline of every section the visibility shader kept (F2).
type aabbRenderer struct {
	g          *gpu
	setLayout  vk.DescriptorSetLayout
	pipeLayout vk.PipelineLayout
	pipeline   vk.Pipeline
	pool       vk.DescriptorPool
	sets       []vk.DescriptorSet
	ready      bool
}

func newAABBRenderer(g *gpu, pass vk.RenderPass, uniforms [framesInFlight]*buffer, lines bool) *aabbRenderer {
	a := &aabbRenderer{g: g}
	a.setLayout, a.pool, a.sets = descriptorSets(g, framesInFlight,
		binding(0, vk.DescriptorTypeStorageBuffer, vk.ShaderStageVertex),
		binding(1, vk.DescriptorTypeUniformBuffer, vk.ShaderStageVertex))
	a.pipeLayout = pipelineLayout(g, []vk.DescriptorSetLayout{a.setLayout}, nil)
	for i, set := range a.sets {
		vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{writeBuffer(set, 1, vk.DescriptorTypeUniformBuffer, uniforms[i])})
	}
	if lines {
		a.pipeline = createGraphicsPipeline(g, graphicsSpec{
			vert: shaders.AABBVert, frag: shaders.AABBFrag, layout: a.pipeLayout, pass: pass,
			topology: vk.TopologyLineList, polygon: vk.PolygonModeLine, cull: vk.CullModeNone,
		})
	}
	return a
}

func (a *aabbRenderer) writeOutputs(b *visibilityBuffers) {
	for i, set := range a.sets {
		vk.UpdateDescriptorSets(a.g.device, []vk.WriteDescriptorSet{writeBuffer(set, 0, vk.DescriptorTypeStorageBuffer, b.outputs[i])})
	}
	a.ready = true
}

func (a *aabbRenderer) draw(f *frame, instances uint32) {
	if a.pipeline == 0 || !a.ready || instances == 0 {
		return
	}
	vk.CmdBindPipeline(f.cmd, vk.PipelineBindPointGraphics, a.pipeline)
	vk.CmdBindDescriptorSets(f.cmd, vk.PipelineBindPointGraphics, a.pipeLayout, 0, []vk.DescriptorSet{a.sets[f.slot]})
	vk.CmdDraw(f.cmd, 24, instances, 0, 0)
}

func (a *aabbRenderer) destroy() {
	g := a.g
	if a.pipeline != 0 {
		vk.DestroyPipeline(g.device, a.pipeline)
	}
	vk.DestroyDescriptorPool(g.device, a.pool)
	vk.DestroyPipelineLayout(g.device, a.pipeLayout)
	vk.DestroyDescriptorSetLayout(g.device, a.setLayout)
}
