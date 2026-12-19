//go:build render

package render

import (
	"cmp"
	"math"
	"slices"
	"unsafe"

	"github.com/go-gl/mathgl/mgl32"

	"azaleajs/internal/core"
	"azaleajs/internal/render/mesh"
	"azaleajs/internal/render/shaders"
	"azaleajs/internal/render/vk"
	"azaleajs/internal/world"
)

type renderConfig struct {
	wireframe        bool
	renderAABBs      bool
	disableVisiblity bool
	renderDistance   int32
	workers          int
}

type sectionMesh struct {
	buf         *buffer
	indexOffset uint64
	indexCount  uint32
}

type visibilityUniform struct {
	ViewProj     mgl32.Mat4
	GridOriginWS [4]float32
	Radius       int32
	Height       int32
	_            [2]int32
}

type worldRenderer struct {
	g      *gpu
	assets *mesh.BlockAssets
	anim   *mesh.AnimationManager
	atlas  *texture
	mesher *mesh.Mesher

	blocks map[core.ChunkSectionPos]*sectionMesh
	water  map[core.ChunkSectionPos]*sectionMesh

	pass         vk.RenderPass
	framebuffers []vk.Framebuffer

	setLayout vk.DescriptorSetLayout
	pool      vk.DescriptorPool
	sets      []vk.DescriptorSet
	layout    vk.PipelineLayout
	block     vk.Pipeline
	blockWire vk.Pipeline
	waterPipe vk.Pipeline
	waterWire vk.Pipeline

	visUniforms [framesInFlight]*buffer
	visBuffers  *visibilityBuffers
	hiz         *hizCompute
	vis         *visibilityCompute
	aabb        *aabbRenderer
}

func newWorldRenderer(g *gpu, t *targets, assets *mesh.BlockAssets, uniforms [framesInFlight]*buffer) (*worldRenderer, error) {
	atlasImage := mesh.InitialAtlasImage(assets.Atlas, assets.Models.BlockTextures)
	atlas, err := g.newTexture(uint32(atlasImage.Rect.Dx()), uint32(atlasImage.Rect.Dy()), vk.FormatR8G8B8A8Srgb, atlasImage.Pix)
	if err != nil {
		return nil, err
	}
	w := &worldRenderer{
		g:      g,
		assets: assets,
		anim:   assets.NewAnimationManager(),
		atlas:  atlas,
		blocks: map[core.ChunkSectionPos]*sectionMesh{},
		water:  map[core.ChunkSectionPos]*sectionMesh{},
	}
	w.pass = createRenderPass(g, passSpec{
		colorFormat: t.format, colorLoad: vk.AttachmentLoadOpClear, colorInitial: vk.ImageLayoutUndefined, colorFinal: vk.ImageLayoutColorAttachmentOptimal,
		withDepth: true, depthLoad: vk.AttachmentLoadOpClear, depthInitial: vk.ImageLayoutUndefined, depthFinal: vk.ImageLayoutShaderReadOnlyOptimal,
		externalDependency: true,
		dependency: vk.SubpassDependency{
			SrcSubpass: 0, DstSubpass: vk.SubpassExternal,
			SrcStageMask: vk.PipelineStageEarlyFragmentTests | vk.PipelineStageLateFragmentTests, SrcAccessMask: vk.AccessDepthStencilAttachmentWrite,
			DstStageMask: vk.PipelineStageComputeShader, DstAccessMask: vk.AccessShaderRead,
			DependencyFlags: vk.DependencyByRegion,
		},
	})
	w.framebuffers = t.framebuffers(w.pass, false)

	w.setLayout, w.pool, w.sets = descriptorSets(g, framesInFlight,
		binding(0, vk.DescriptorTypeCombinedImageSampler, vk.ShaderStageFragment),
		binding(1, vk.DescriptorTypeUniformBuffer, vk.ShaderStageVertex))
	for i, set := range w.sets {
		vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{
			writeImage(set, 0, vk.DescriptorTypeCombinedImageSampler, atlas.sampler, atlas.img.view, vk.ImageLayoutShaderReadOnlyOptimal),
			writeBuffer(set, 1, vk.DescriptorTypeUniformBuffer, uniforms[i]),
		})
	}
	w.layout = pipelineLayout(g, []vk.DescriptorSetLayout{w.setLayout}, nil)

	spec := func(frag []byte, polygon uint32, blend, depthWrite bool) graphicsSpec {
		s := graphicsSpec{
			vert: shaders.TerrainVert, frag: frag, layout: w.layout, pass: w.pass, stride: uint32(unsafe.Sizeof(mesh.BlockVertex{})),
			attributes: blockVertexAttributes(), topology: vk.TopologyTriangleList, polygon: polygon, cull: vk.CullModeBack,
			depthTest: true, depthWrite: depthWrite,
		}
		if blend {
			s.blend = &vk.PipelineColorBlendAttachmentState{
				BlendEnable: vk.True, SrcColorBlendFactor: vk.BlendFactorSrcAlpha, DstColorBlendFactor: vk.BlendFactorOneMinusSrcAlpha,
				ColorBlendOp: vk.BlendOpAdd, SrcAlphaBlendFactor: vk.BlendFactorOne, DstAlphaBlendFactor: vk.BlendFactorZero,
				AlphaBlendOp: vk.BlendOpAdd, ColorWriteMask: vk.ColorComponentRGBA,
			}
		}
		return s
	}
	w.block = createGraphicsPipeline(g, spec(shaders.BlockFrag, vk.PolygonModeFill, false, true))
	w.waterPipe = createGraphicsPipeline(g, spec(shaders.WaterFrag, vk.PolygonModeFill, true, false))
	if g.fillModeNonSolid {
		w.blockWire = createGraphicsPipeline(g, spec(shaders.BlockFrag, vk.PolygonModeLine, false, true))
		w.waterWire = createGraphicsPipeline(g, spec(shaders.WaterFrag, vk.PolygonModeLine, true, false))
	}

	for i := range w.visUniforms {
		w.visUniforms[i] = g.mustBuffer(uint64(unsafe.Sizeof(visibilityUniform{})), vk.BufferUsageUniformBuffer, true)
	}
	w.hiz = newHiZCompute(g, t)
	w.vis = newVisibilityCompute(g, t, w.visUniforms)
	w.aabb = newAABBRenderer(g, w.pass, w.visUniforms, g.fillModeNonSolid)
	return w, nil
}

func (w *worldRenderer) world() *world.World {
	if w.mesher == nil {
		return nil
	}
	return w.mesher.World()
}

func (w *worldRenderer) tick() { w.anim.Tick() }

func (w *worldRenderer) updateVisibility(slot int, cameraPos mgl32.Vec3) {
	if w.mesher == nil || w.visBuffers == nil {
		return
	}
	cx := int32(math.Floor(float64(cameraPos[0] / 16)))
	cz := int32(math.Floor(float64(cameraPos[2] / 16)))
	snap := w.visBuffers.snapshot(slot, cx, cz, w.mesher.World().Chunks.MinY())
	w.mesher.UpdateVisibility(snap)
}

func (w *worldRenderer) apply(update worldUpdate, config renderConfig) {
	switch u := update.(type) {
	case chunkAdded:
		if w.mesher != nil {
			w.mesher.SubmitChunk(u.pos)
		}
	case sectionChanged:
		if w.mesher != nil && w.visBuffers != nil {
			w.mesher.SubmitSection(u.pos)
		}
	case worldAdded:
		_ = vk.QueueWaitIdle(w.g.queue)
		height := (int32(u.world.Chunks.Height()) - u.world.Chunks.MinY()) / 16
		w.resizeVisibility(config.renderDistance, height)
		if w.mesher != nil {
			w.mesher.Close()
		}
		w.mesher = mesh.NewMesher(w.assets, u.world, config.workers)
	}
}

func (w *worldRenderer) resizeVisibility(radius, height int32) {
	if w.visBuffers != nil && w.visBuffers.radius == radius && w.visBuffers.height == height {
		return
	}
	_ = vk.QueueWaitIdle(w.g.queue)
	if w.visBuffers != nil {
		w.visBuffers.destroy()
	}
	w.visBuffers = newVisibilityBuffers(w.g, radius, height)
	w.vis.writeOutputs(w.visBuffers)
	w.aabb.writeOutputs(w.visBuffers)
}

func (w *worldRenderer) render(f *frame) {
	if w.visBuffers != nil {
		var minY int32
		if w.mesher != nil {
			minY = w.mesher.World().Chunks.MinY()
		}
		uniform := visibilityUniform{
			ViewProj: f.viewProj,
			GridOriginWS: [4]float32{
				float32(math.Floor(float64(f.cameraPos[0]/16))) * 16,
				float32(minY/16) * 16,
				float32(math.Floor(float64(f.cameraPos[2]/16))) * 16,
				0,
			},
			Radius: f.config.renderDistance,
			Height: w.visBuffers.height,
		}
		copy(w.visUniforms[f.slot].bytes(), bytesOf([]visibilityUniform{uniform}))
	}

	w.uploadMeshes(f)
	f.stamp(stampStartUploadDirty, false)
	w.uploadAnimatedTextures(f)
	f.stamp(stampEndUploadDirty, true)

	f.stamp(stampStartTerrain, false)
	sky := [4]float32{0.47, 0.655, 1, 1}
	if f.r.targets.srgb() {
		sky = [4]float32{0.188, 0.386, 1, 1}
	}
	beginPass(f.cmd, w.pass, w.framebuffers[f.image], f.r.targets.extent, []vk.ClearValue{colorClear(sky), {}})
	w.draw(f)
	if w.visBuffers != nil && f.config.renderAABBs {
		side := uint32(f.config.renderDistance*2 + 1)
		w.aabb.draw(f, side*side*uint32(w.visBuffers.height))
	}
	vk.CmdEndRenderPass(f.cmd)
	f.stamp(stampEndTerrain, true)

	f.stamp(stampStartHiZ, false)
	w.hiz.dispatch(f)
	f.stamp(stampEndHiZ, true)

	f.stamp(stampStartVisibility, true)
	if w.visBuffers != nil && !f.config.disableVisiblity {
		w.vis.dispatch(f, w.visBuffers)
		bufferBarrier(f.cmd, []vk.Buffer{w.visBuffers.outputs[f.slot].handle}, vk.AccessShaderWrite, vk.AccessShaderRead,
			vk.PipelineStageComputeShader, vk.PipelineStageVertexShader)
	}
	f.stamp(stampEndVisibility, true)
}

func colorClear(c [4]float32) vk.ClearValue {
	return vk.ClearValue{math.Float32bits(c[0]), math.Float32bits(c[1]), math.Float32bits(c[2]), math.Float32bits(c[3])}
}

func (w *worldRenderer) uploadMeshes(f *frame) {
	if w.mesher == nil {
		return
	}
	var touched []vk.Buffer
	for {
		result, ok := w.mesher.Poll()
		if !ok {
			break
		}
		for _, part := range []struct {
			data  mesh.MeshData
			store map[core.ChunkSectionPos]*sectionMesh
		}{{result.Blocks, w.blocks}, {result.Water, w.water}} {
			if len(part.data.Vertices) == 0 {
				continue
			}
			vertexBytes := bytesOf(part.data.Vertices)
			indexBytes := bytesOf(part.data.Indices)
			data := make([]byte, 0, len(vertexBytes)+len(indexBytes))
			data = append(append(data, vertexBytes...), indexBytes...)
			buf := w.g.mustBuffer(uint64(len(data)), vk.BufferUsageVertexBuffer|vk.BufferUsageIndexBuffer|vk.BufferUsageTransferDst, false)
			f.upload(data, buf.handle, 0)
			touched = append(touched, buf.handle)
			if old, ok := part.store[part.data.Section]; ok {
				f.later(func() { w.g.destroyBuffer(old.buf) })
			}
			part.store[part.data.Section] = &sectionMesh{buf: buf, indexOffset: uint64(len(vertexBytes)), indexCount: uint32(len(part.data.Indices))}
		}
	}
	bufferBarrier(f.cmd, touched, vk.AccessTransferWrite, vk.AccessVertexAttributeRead|vk.AccessIndexRead,
		vk.PipelineStageTransfer, vk.PipelineStageVertexInput)
}

func (w *worldRenderer) uploadAnimatedTextures(f *frame) {
	dirty := w.anim.TakeDirty()
	if len(dirty) == 0 {
		return
	}
	var data []byte
	regions := make([]vk.BufferImageCopy, 0, len(dirty))
	for _, frame := range dirty {
		regions = append(regions, vk.BufferImageCopy{
			BufferOffset:     uint64(len(data)),
			ImageSubresource: vk.ImageSubresourceLayers{AspectMask: vk.ImageAspectColor, LayerCount: 1},
			ImageOffset:      vk.Offset3D{X: int32(frame.Sprite.X), Y: int32(frame.Sprite.Y)},
			ImageExtent:      vk.Extent3D{Width: frame.Width, Height: frame.Height, Depth: 1},
		})
		data = append(data, frame.Pixels...)
	}
	img := w.atlas.img.handle
	imageBarrier(f.cmd, img, vk.ImageAspectColor, 0, 1, vk.ImageLayoutShaderReadOnlyOptimal, vk.ImageLayoutTransferDstOptimal,
		vk.AccessShaderRead, vk.AccessTransferWrite, vk.PipelineStageFragmentShader, vk.PipelineStageTransfer)
	staging := w.g.stagingWith(data)
	vk.CmdCopyBufferToImage(f.cmd, staging.handle, img, vk.ImageLayoutTransferDstOptimal, regions)
	f.later(func() { w.g.destroyBuffer(staging) })
	imageBarrier(f.cmd, img, vk.ImageAspectColor, 0, 1, vk.ImageLayoutTransferDstOptimal, vk.ImageLayoutShaderReadOnlyOptimal,
		vk.AccessTransferWrite, vk.AccessShaderRead, vk.PipelineStageTransfer, vk.PipelineStageFragmentShader)
}

func sectionBounds(pos core.ChunkSectionPos) ([3]float32, [3]float32) {
	lo := [3]float32{float32(pos.X) * 16, float32(pos.Y) * 16, float32(pos.Z) * 16}
	return lo, [3]float32{lo[0] + 16, lo[1] + 16, lo[2] + 16}
}

func (w *worldRenderer) draw(f *frame) {
	viewProj := [16]float32(f.viewProj)
	pipeline := w.block
	if f.config.wireframe && w.blockWire != 0 {
		pipeline = w.blockWire
	}
	vk.CmdBindPipeline(f.cmd, vk.PipelineBindPointGraphics, pipeline)
	vk.CmdBindDescriptorSets(f.cmd, vk.PipelineBindPointGraphics, w.layout, 0, []vk.DescriptorSet{w.sets[f.slot]})
	drawMesh := func(pos core.ChunkSectionPos, m *sectionMesh) {
		lo, hi := sectionBounds(pos)
		if !mesh.AABBVisible(viewProj, lo, hi) {
			return
		}
		vk.CmdBindVertexBuffer(f.cmd, m.buf.handle, 0)
		vk.CmdBindIndexBuffer(f.cmd, m.buf.handle, m.indexOffset, vk.IndexTypeUint32)
		vk.CmdDrawIndexed(f.cmd, m.indexCount, 1, 0, 0, 0)
	}
	for pos, m := range w.blocks {
		drawMesh(pos, m)
	}

	pipeline = w.waterPipe
	if f.config.wireframe && w.waterWire != 0 {
		pipeline = w.waterWire
	}
	vk.CmdBindPipeline(f.cmd, vk.PipelineBindPointGraphics, pipeline)
	type waterDraw struct {
		pos      core.ChunkSectionPos
		distance float32
	}
	order := make([]waterDraw, 0, len(w.water))
	for pos := range w.water {
		center := mgl32.Vec3{float32(pos.X)*16 + 8, float32(pos.Y)*16 + 8, float32(pos.Z)*16 + 8}
		d := center.Sub(f.cameraPos)
		order = append(order, waterDraw{pos, d.Dot(d)})
	}
	slices.SortStableFunc(order, func(a, b waterDraw) int { return cmp.Compare(a.distance, b.distance) })
	for _, d := range order {
		drawMesh(d.pos, w.water[d.pos])
	}
}

func (w *worldRenderer) recreate(t *targets) {
	destroyFramebuffers(w.g, w.framebuffers)
	w.framebuffers = t.framebuffers(w.pass, false)
	w.hiz.recreate(t)
	w.vis.writeImages(t)
}

func (w *worldRenderer) destroy() {
	g := w.g
	if w.mesher != nil {
		w.mesher.Close()
	}
	for _, m := range w.blocks {
		g.destroyBuffer(m.buf)
	}
	for _, m := range w.water {
		g.destroyBuffer(m.buf)
	}
	destroyFramebuffers(g, w.framebuffers)
	vk.DestroyRenderPass(g.device, w.pass)
	for _, p := range []vk.Pipeline{w.block, w.blockWire, w.waterPipe, w.waterWire} {
		if p != 0 {
			vk.DestroyPipeline(g.device, p)
		}
	}
	vk.DestroyPipelineLayout(g.device, w.layout)
	vk.DestroyDescriptorPool(g.device, w.pool)
	vk.DestroyDescriptorSetLayout(g.device, w.setLayout)
	g.destroyTexture(w.atlas)
	if w.visBuffers != nil {
		w.visBuffers.destroy()
	}
	for _, b := range w.visUniforms {
		g.destroyBuffer(b)
	}
	w.hiz.destroy()
	w.vis.destroy()
	w.aabb.destroy()
}
