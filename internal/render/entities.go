//go:build render

package render

import (
	"image"
	"image/draw"
	_ "image/png"
	"os"
	"unsafe"

	"azaleajs/internal/assets"
	"azaleajs/internal/render/entitymodel"
	"azaleajs/internal/render/shaders"
	"azaleajs/internal/render/vk"
)

const maxEntityTextures = 1024

// textureManager holds the entity textures behind one descriptor array. Every slot starts as a white texture, so
// the array is always fully written and no descriptor-indexing features are needed.
type textureManager struct {
	g        *gpu
	models   *assets.Assets
	textures []*texture
	byName   map[string]uint32
	failed   map[string]bool
	dirty    [framesInFlight]bool
	layout   vk.DescriptorSetLayout
	pool     vk.DescriptorPool
	sets     []vk.DescriptorSet
}

func newTextureManager(g *gpu, models *assets.Assets) (*textureManager, error) {
	white, err := g.newTexture(1, 1, vk.FormatR8G8B8A8Srgb, []byte{255, 255, 255, 255})
	if err != nil {
		return nil, err
	}
	m := &textureManager{g: g, models: models, textures: []*texture{white}, byName: map[string]uint32{}, failed: map[string]bool{}}
	m.layout, m.pool, m.sets = descriptorSets(g, framesInFlight, vk.DescriptorSetLayoutBinding{
		Binding: 0, DescriptorType: vk.DescriptorTypeCombinedImageSampler, DescriptorCount: maxEntityTextures, StageFlags: vk.ShaderStageFragment,
	})
	for i := range m.sets {
		m.write(i)
	}
	return m, nil
}

func (m *textureManager) Texture(assetPath string) (uint32, bool) {
	if id, ok := m.byName[assetPath]; ok {
		return id, true
	}
	if m.failed[assetPath] {
		return 0, false
	}
	pixels, w, h, err := loadRGBA(m.models.GetPath(assetPath))
	if err != nil {
		logf("couldn't load texture %s: %v", assetPath, err)
		m.failed[assetPath] = true
		return 0, false
	}
	return m.insert(assetPath, w, h, pixels)
}

func (m *textureManager) Solid(key string, width, height uint32, rgba []byte) uint32 {
	if id, ok := m.byName[key]; ok {
		return id
	}
	id, _ := m.insert(key, width, height, rgba)
	return id
}

func (m *textureManager) insert(key string, width, height uint32, rgba []byte) (uint32, bool) {
	if len(m.textures) >= maxEntityTextures {
		return 0, false
	}
	tex, err := m.g.newTexture(width, height, vk.FormatR8G8B8A8Srgb, rgba)
	if err != nil {
		logf("uploading texture %s: %v", key, err)
		m.failed[key] = true
		return 0, false
	}
	id := uint32(len(m.textures))
	m.textures = append(m.textures, tex)
	m.byName[key] = id
	for i := range m.dirty {
		m.dirty[i] = true
	}
	return id, true
}

func (m *textureManager) set(slot int) vk.DescriptorSet {
	if m.dirty[slot] {
		m.write(slot)
		m.dirty[slot] = false
	}
	return m.sets[slot]
}

func (m *textureManager) write(slot int) {
	infos := make([]vk.DescriptorImageInfo, maxEntityTextures)
	for i := range infos {
		tex := m.textures[0]
		if i < len(m.textures) {
			tex = m.textures[i]
		}
		infos[i] = vk.DescriptorImageInfo{Sampler: tex.sampler, ImageView: tex.img.view, ImageLayout: vk.ImageLayoutShaderReadOnlyOptimal}
	}
	vk.UpdateDescriptorSets(m.g.device, []vk.WriteDescriptorSet{{
		SType: vk.StructureTypeWriteDescriptorSet, DstSet: m.sets[slot], DescriptorCount: maxEntityTextures,
		DescriptorType: vk.DescriptorTypeCombinedImageSampler, PImageInfo: &infos[0],
	}})
}

func (m *textureManager) destroy() {
	for _, t := range m.textures {
		m.g.destroyTexture(t)
	}
	vk.DestroyDescriptorPool(m.g.device, m.pool)
	vk.DestroyDescriptorSetLayout(m.g.device, m.layout)
}

func loadRGBA(path string) ([]byte, uint32, uint32, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer file.Close()
	decoded, _, err := image.Decode(file)
	if err != nil {
		return nil, 0, 0, err
	}
	bounds := decoded.Bounds()
	rgba := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Rect, decoded, bounds.Min, draw.Src)
	return rgba.Pix, uint32(bounds.Dx()), uint32(bounds.Dy()), nil
}

type entityPush struct {
	Texture         uint32
	TransformOffset uint32
}

type entityRenderer struct {
	g            *gpu
	models       map[string]*entitymodel.Model
	vertexData   entitymodel.VertexBuffer
	vertices     *buffer
	animator     *entitymodel.Animator
	transforms   [framesInFlight]*buffer
	pass         vk.RenderPass
	framebuffers []vk.Framebuffer
	worldLayout  vk.DescriptorSetLayout
	pool         vk.DescriptorPool
	worldSets    []vk.DescriptorSet
	pipeLayout   vk.PipelineLayout
	pipeline     vk.Pipeline
}

func newEntityRenderer(g *gpu, t *targets, minecraftDir string, uniforms [framesInFlight]*buffer, textures *textureManager) (*entityRenderer, error) {
	models, err := entitymodel.Load(minecraftDir)
	if err != nil {
		return nil, err
	}
	e := &entityRenderer{g: g, models: models, animator: entitymodel.NewAnimator()}
	e.vertexData = entitymodel.BuildVertexBuffer(models)
	data := bytesOf(e.vertexData.Vertices)
	e.vertices = g.mustBuffer(uint64(len(data)), vk.BufferUsageVertexBuffer|vk.BufferUsageTransferDst, false)
	staging := g.stagingWith(data)
	err = g.submitNow(func(cmd vk.CommandBuffer) {
		vk.CmdCopyBuffer(cmd, staging.handle, e.vertices.handle, []vk.BufferCopy{{Size: uint64(len(data))}})
	})
	g.destroyBuffer(staging)
	if err != nil {
		return nil, err
	}
	for i := range e.transforms {
		e.transforms[i] = g.mustBuffer(entitymodel.MaxTransforms*64, vk.BufferUsageStorageBuffer, true)
	}

	e.pass = createRenderPass(g, passSpec{
		colorFormat: t.format, colorLoad: vk.AttachmentLoadOpLoad, colorInitial: vk.ImageLayoutColorAttachmentOptimal, colorFinal: vk.ImageLayoutColorAttachmentOptimal,
		withDepth: true, depthLoad: vk.AttachmentLoadOpLoad, depthInitial: vk.ImageLayoutShaderReadOnlyOptimal, depthFinal: vk.ImageLayoutDepthStencilAttachmentOptimal,
		externalDependency: true,
		dependency: vk.SubpassDependency{
			SrcSubpass: vk.SubpassExternal, DstSubpass: 0,
			SrcStageMask: vk.PipelineStageComputeShader, DstStageMask: vk.PipelineStageEarlyFragmentTests | vk.PipelineStageLateFragmentTests,
			SrcAccessMask: vk.AccessShaderRead, DstAccessMask: vk.AccessDepthStencilAttachmentWrite,
			DependencyFlags: vk.DependencyByRegion,
		},
	})
	e.framebuffers = t.framebuffers(e.pass, false)

	e.worldLayout, e.pool, e.worldSets = descriptorSets(g, framesInFlight,
		binding(0, vk.DescriptorTypeUniformBuffer, vk.ShaderStageVertex),
		binding(1, vk.DescriptorTypeStorageBuffer, vk.ShaderStageVertex))
	for i, set := range e.worldSets {
		vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{
			writeBuffer(set, 0, vk.DescriptorTypeUniformBuffer, uniforms[i]),
			writeBuffer(set, 1, vk.DescriptorTypeStorageBuffer, e.transforms[i]),
		})
	}
	e.pipeLayout = pipelineLayout(g, []vk.DescriptorSetLayout{e.worldLayout, textures.layout}, []vk.PushConstantRange{{
		StageFlags: vk.ShaderStageVertex | vk.ShaderStageFragment, Size: uint32(unsafe.Sizeof(entityPush{})),
	}})
	e.pipeline = createGraphicsPipeline(g, graphicsSpec{
		vert: shaders.EntityVert, frag: shaders.EntityFrag, layout: e.pipeLayout, pass: e.pass, stride: uint32(unsafe.Sizeof(entitymodel.Vertex{})),
		attributes: []vk.VertexInputAttributeDescription{
			{Location: 0, Format: vk.FormatR32G32B32Sfloat, Offset: 0},
			{Location: 1, Format: vk.FormatR32Uint, Offset: 12},
			{Location: 2, Format: vk.FormatR32G32Sfloat, Offset: 16},
		},
		topology: vk.TopologyTriangleList, polygon: vk.PolygonModeFill, cull: vk.CullModeNone, depthTest: true, depthWrite: true,
	})
	return e, nil
}

func (e *entityRenderer) render(f *frame, textures *textureManager, entities []EntitySnapshot, path [][3]float64, dt float32) {
	instances := make([]entitymodel.Instance, len(entities))
	for i, s := range entities {
		instances[i] = entitymodel.Instance{Handle: s.Handle, Kind: s.Kind, Pos: s.Pos, Yaw: s.Yaw, Pitch: s.Pitch, Width: s.Width, Height: s.Height}
	}
	out := e.animator.Frame(e.models, e.vertexData, instances, path, dt, textures)
	if len(out.Draws) == 0 {
		return
	}
	copy(e.transforms[f.slot].bytes(), bytesOf(out.Transforms))

	beginPass(f.cmd, e.pass, e.framebuffers[f.image], f.r.targets.extent, nil)
	vk.CmdBindVertexBuffer(f.cmd, e.vertices.handle, 0)
	vk.CmdBindPipeline(f.cmd, vk.PipelineBindPointGraphics, e.pipeline)
	vk.CmdBindDescriptorSets(f.cmd, vk.PipelineBindPointGraphics, e.pipeLayout, 0, []vk.DescriptorSet{e.worldSets[f.slot], textures.set(f.slot)})
	for _, d := range out.Draws {
		push := entityPush{Texture: d.Texture, TransformOffset: d.TransformOffset}
		vk.CmdPushConstants(f.cmd, e.pipeLayout, vk.ShaderStageVertex|vk.ShaderStageFragment, 0, unsafe.Pointer(&push), uint32(unsafe.Sizeof(push)))
		vk.CmdDraw(f.cmd, d.VertexCount, 1, d.VertexOffset, 0)
	}
	vk.CmdEndRenderPass(f.cmd)
}

func (e *entityRenderer) recreate(t *targets) {
	destroyFramebuffers(e.g, e.framebuffers)
	e.framebuffers = t.framebuffers(e.pass, false)
}

func (e *entityRenderer) destroy() {
	g := e.g
	destroyFramebuffers(g, e.framebuffers)
	vk.DestroyRenderPass(g.device, e.pass)
	vk.DestroyPipeline(g.device, e.pipeline)
	vk.DestroyPipelineLayout(g.device, e.pipeLayout)
	vk.DestroyDescriptorPool(g.device, e.pool)
	vk.DestroyDescriptorSetLayout(g.device, e.worldLayout)
	g.destroyBuffer(e.vertices)
	for _, b := range e.transforms {
		g.destroyBuffer(b)
	}
}
