//go:build render

package render

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"time"
	"unsafe"

	"github.com/go-gl/mathgl/mgl32"

	"azaleajs/internal/core"
	"azaleajs/internal/physics"
	"azaleajs/internal/render/mesh"
	"azaleajs/internal/render/shaders"
	"azaleajs/internal/render/vk"
	"azaleajs/internal/render/window"
)

type frameSlot struct {
	cmd            vk.CommandBuffer
	fence          vk.Fence
	imageAvailable vk.Semaphore
	queries        vk.QueryPool
	submitted      bool
	deletions      []func()
}

// frame is one frame being recorded.
type frame struct {
	r         *renderer
	cmd       vk.CommandBuffer
	slot      int
	image     int
	viewProj  mgl32.Mat4
	cameraPos mgl32.Vec3
	config    renderConfig
}

// later runs fn once this frame slot's commands have finished on the GPU.
func (f *frame) later(fn func()) {
	s := &f.r.slots[f.slot]
	s.deletions = append(s.deletions, fn)
}

func (f *frame) upload(data []byte, dst vk.Buffer, offset uint64) {
	staging := f.r.g.stagingWith(data)
	vk.CmdCopyBuffer(f.cmd, staging.handle, dst, []vk.BufferCopy{{DstOffset: offset, Size: uint64(len(data))}})
	f.later(func() { f.r.g.destroyBuffer(staging) })
}

func (f *frame) stamp(index int, bottom bool) {
	pool := f.r.slots[f.slot].queries
	if pool == 0 {
		return
	}
	stage := uint32(vk.PipelineStageTopOfPipe)
	if bottom {
		stage = vk.PipelineStageBottomOfPipe
	}
	vk.CmdWriteTimestamp(f.cmd, stage, pool, uint32(index))
}

type rendererArgs struct {
	debug      bool
	timestamps bool
	assets     string
}

type renderer struct {
	g       *gpu
	targets *targets
	win     window.Window
	width   uint32
	height  uint32

	shouldRecreate bool
	cmdPool        vk.CommandPool
	slots          [framesInFlight]frameSlot
	renderFinished []vk.Semaphore
	current        int

	uniforms [framesInFlight]*buffer
	world    *worldRenderer
	entities *entityRenderer
	textures *textureManager
	ui       *uiRenderer
	font     *uiFont

	camera     Camera
	projection Projection
	controller CameraController

	config        renderConfig
	viewMode      ViewMode
	thirdDistance float32
	followEye     *mgl32.Vec3
	lastDT        float32
	showDebug     bool
	tickAccum     time.Duration
	timings       *Timings
	lastFrameMs   float64
}

func newRenderer(win window.Window, width, height uint32, args rendererArgs) (*renderer, error) {
	g, err := newGPU(win, args.debug)
	if err != nil {
		return nil, err
	}
	r := &renderer{g: g, win: win, width: width, height: height}
	if err := r.init(width, height, args); err != nil {
		r.destroy()
		return nil, err
	}
	return r, nil
}

func (r *renderer) init(width, height uint32, args rendererArgs) error {
	g := r.g
	var err error
	if r.targets, err = newTargets(g, width, height); err != nil {
		return err
	}
	blockAssets, err := mesh.LoadBlockAssets(args.assets, g.props.MaxImageDimension2D())
	if err != nil {
		return fmt.Errorf("loading assets from %s: %w", args.assets, err)
	}
	for i := range r.uniforms {
		r.uniforms[i] = g.mustBuffer(64, vk.BufferUsageUniformBuffer, true)
	}
	if r.textures, err = newTextureManager(g, blockAssets.Models); err != nil {
		return err
	}
	if r.entities, err = newEntityRenderer(g, r.targets, args.assets, r.uniforms, r.textures); err != nil {
		return err
	}
	if r.world, err = newWorldRenderer(g, r.targets, blockAssets, r.uniforms); err != nil {
		return err
	}
	r.font = newUIFont()
	if r.ui, err = newUIRenderer(g, r.targets, r.font); err != nil {
		return err
	}
	r.cmdPool, err = vk.CreateCommandPool(g.device, &vk.CommandPoolCreateInfo{
		SType: vk.StructureTypeCommandPoolCreateInfo, Flags: vk.CommandPoolCreateResetCommandBuffer, QueueFamilyIndex: g.family,
	})
	if err != nil {
		return err
	}
	cmds, err := vk.AllocateCommandBuffers(g.device, &vk.CommandBufferAllocateInfo{
		SType: vk.StructureTypeCommandBufferAllocateInfo, CommandPool: r.cmdPool, Level: vk.CommandBufferLevelPrimary, CommandBufferCount: framesInFlight,
	})
	if err != nil {
		return err
	}
	for i := range r.slots {
		s := &r.slots[i]
		s.cmd = cmds[i]
		if s.fence, err = vk.CreateFence(g.device, true); err != nil {
			return err
		}
		if s.imageAvailable, err = vk.CreateSemaphore(g.device); err != nil {
			return err
		}
		if args.timestamps && g.timestampsValid {
			s.queries, err = vk.CreateQueryPool(g.device, &vk.QueryPoolCreateInfo{
				SType: vk.StructureTypeQueryPoolCreateInfo, QueryType: vk.QueryTypeTimestamp, QueryCount: stampCount,
			})
			if err != nil {
				return err
			}
		}
	}
	if err := r.makeRenderFinished(); err != nil {
		return err
	}
	r.camera = NewCamera(mgl32.Vec3{0, 100, 0}, 0, 0)
	r.projection = NewProjection(r.targets.extent.Width, r.targets.extent.Height, 90, 0.1)
	r.controller = NewCameraController(4, 1)
	r.config = renderConfig{renderDistance: 32, workers: max(runtime.NumCPU()/2, 1)}
	r.thirdDistance = 4
	return nil
}

func (r *renderer) makeRenderFinished() error {
	for _, s := range r.renderFinished {
		vk.DestroySemaphore(r.g.device, s)
	}
	r.renderFinished = nil
	for range r.targets.count() {
		s, err := vk.CreateSemaphore(r.g.device)
		if err != nil {
			return err
		}
		r.renderFinished = append(r.renderFinished, s)
	}
	return nil
}

// thirdPersonReach is vanilla's Camera.getMaxZoom: eight rays from around the eyes back to the wanted distance; the
// camera stops just short of the first block they hit.
func (r *renderer) thirdPersonReach(eye, forward mgl32.Vec3) float32 {
	wanted := r.thirdDistance
	w := r.world.world()
	if w == nil {
		return wanted
	}
	back := forward.Mul(-wanted)
	reach := wanted
	for corner := range 8 {
		offset := mgl32.Vec3{-0.1, -0.1, -0.1}
		for axis := range 3 {
			if corner&(1<<axis) != 0 {
				offset[axis] = 0.1
			}
		}
		from := eye.Add(offset)
		to := from.Add(back)
		hit := physics.Clip(w, physics.ClipContext{
			From:       core.Vec3{X: float64(from[0]), Y: float64(from[1]), Z: float64(from[2])},
			To:         core.Vec3{X: float64(to[0]), Y: float64(to[1]), Z: float64(to[2])},
			BlockShape: physics.ShapeVisual,
			FluidPick:  physics.FluidPickNone,
		})
		if hit.Miss {
			continue
		}
		location := mgl32.Vec3{float32(hit.Location.X), float32(hit.Location.Y), float32(hit.Location.Z)}
		if d := location.Sub(from).Len(); d < reach {
			reach = d
		}
	}
	return max(reach-0.1, 0)
}

// update moves the camera, following the bot unless in free mode, and ticks texture animations.
func (r *renderer) update(dt time.Duration, scene Scene) {
	r.lastDT = float32(dt.Seconds())
	if bot := scene.Followed; bot != nil && r.viewMode != FreeCamera {
		target := mgl32.Vec3{float32(bot.Pos[0]), float32(bot.Pos[1]) + bot.EyeHeight, float32(bot.Pos[2])}
		eye := target
		if r.followEye != nil {
			if d := r.followEye.Sub(target); d.Dot(d) < 64 {
				t := float32(1 - math.Exp(float64(-r.lastDT*20)))
				eye = r.followEye.Add(target.Sub(*r.followEye).Mul(t))
			}
		}
		r.followEye = &eye
		r.camera.SetMinecraftRotation(bot.Yaw, bot.Pitch)
		if r.viewMode == ThirdPerson {
			forward := r.camera.Forward()
			r.camera.Position = eye.Sub(forward.Mul(r.thirdPersonReach(eye, forward)))
		} else {
			r.camera.Position = eye
		}
	} else {
		r.followEye = nil
		r.controller.Update(&r.camera, dt)
	}
	r.tickAccum += dt
	for r.tickAccum >= 50*time.Millisecond {
		r.tickAccum -= 50 * time.Millisecond
		r.world.tick()
	}
}

func (r *renderer) processKey(key Key, pressed bool) {
	if r.viewMode == FreeCamera && r.controller.ProcessKey(key, pressed) {
		return
	}
	if !pressed {
		return
	}
	switch key {
	case KeyF5:
		r.viewMode = r.viewMode.next()
	case KeyF1:
		r.showDebug = !r.showDebug
	case KeyF4:
		r.config.disableVisiblity = !r.config.disableVisiblity
	case KeyF3:
		r.config.wireframe = !r.config.wireframe
	case KeyF2:
		r.config.renderAABBs = !r.config.renderAABBs
	}
}

func (r *renderer) scroll(lines float32) {
	if r.viewMode == ThirdPerson {
		r.thirdDistance = min(max(r.thirdDistance-lines, 1), 32)
		return
	}
	r.controller.HandleScroll(lines)
}

func (r *renderer) resize(width, height uint32) {
	if width == 0 || height == 0 {
		return
	}
	r.projection.Resize(width, height)
	r.width, r.height = width, height
	r.shouldRecreate = true
}

func (r *renderer) maybeRecreate() error {
	if !r.shouldRecreate {
		return nil
	}
	_ = vk.DeviceWaitIdle(r.g.device)
	if err := r.targets.recreate(r.width, r.height); err != nil {
		return err
	}
	r.projection.Resize(r.targets.extent.Width, r.targets.extent.Height)
	if err := r.makeRenderFinished(); err != nil {
		return err
	}
	r.world.recreate(r.targets)
	r.entities.recreate(r.targets)
	r.ui.recreate(r.targets)
	r.shouldRecreate = false
	return nil
}

func (r *renderer) readTimings(slot int) {
	s := &r.slots[slot]
	if s.queries == 0 || !s.submitted {
		return
	}
	var ticks [stampCount]uint64
	if vk.GetQueryPoolResults64(r.g.device, s.queries, 0, ticks[:]) == vk.Success {
		t := timingsFromTicks(ticks, r.g.props.TimestampPeriod())
		r.timings = &t
	}
}

const forever = ^uint64(0)

// drawFrame records, submits and presents one frame; with capture, it waits for it and returns its pixels.
func (r *renderer) drawFrame(h *Handle, scene Scene, hud *HudInfo, capture bool) (*image.NRGBA, error) {
	for _, u := range h.takeUpdates() {
		r.world.apply(u, r.config)
	}
	g := r.g
	slot := r.current
	s := &r.slots[slot]
	if err := vk.WaitForFences(g.device, []vk.Fence{s.fence}, forever); err != nil {
		return nil, err
	}
	for _, fn := range s.deletions {
		fn()
	}
	s.deletions = nil
	r.readTimings(slot)
	r.world.updateVisibility(slot, r.camera.Position)

	imageIndex := slot
	if !r.targets.headless {
		index, result := vk.AcquireNextImageKHR(g.device, r.targets.swapchain, forever, s.imageAvailable, 0)
		switch result {
		case vk.Success, vk.SuboptimalKHR:
		case vk.ErrorOutOfDateKHR:
			r.shouldRecreate = true
			return nil, nil
		default:
			return nil, fmt.Errorf("acquiring a swapchain image: %w", vk.Result(result))
		}
		imageIndex = int(index)
	}
	if err := vk.ResetFences(g.device, []vk.Fence{s.fence}); err != nil {
		return nil, err
	}
	r.current = (r.current + 1) % framesInFlight

	cmd := s.cmd
	if err := vk.ResetCommandBuffer(cmd); err != nil {
		return nil, err
	}
	if err := vk.BeginCommandBuffer(cmd, &vk.CommandBufferBeginInfo{SType: vk.StructureTypeCommandBufferBeginInfo, Flags: vk.CommandBufferUsageOneTimeSubmit}); err != nil {
		return nil, err
	}
	if s.queries != 0 {
		vk.CmdResetQueryPool(cmd, s.queries, 0, stampCount)
	}
	f := &frame{
		r: r, cmd: cmd, slot: slot, image: imageIndex,
		viewProj:  r.projection.Matrix().Mul4(r.camera.View()),
		cameraPos: r.camera.Position,
		config:    r.config,
	}
	copy(r.uniforms[slot].bytes(), bytesOf(f.viewProj[:]))
	f.stamp(stampStartFrame, false)

	r.world.render(f)
	path := [][3]float64(nil)
	if hud != nil {
		path = hud.Path
	}
	entities := make([]EntitySnapshot, 0, len(scene.Entities))
	for _, e := range scene.Entities {
		if e.IsFollowed && r.viewMode == FirstPerson {
			continue
		}
		entities = append(entities, e)
	}
	r.entities.render(f, r.textures, entities, path, r.lastDT)

	f.stamp(stampStartUI, false)
	var debug *DebugInfo
	if r.showDebug {
		var mesh float32
		if r.world.mesher != nil {
			mesh = r.world.mesher.AverageMeshTimeMs()
		}
		debug = &DebugInfo{
			FrameTimeMs: r.lastFrameMs, Timings: r.timings, Wireframe: r.config.wireframe, WireframeEnabled: g.fillModeNonSolid,
			AABBs: r.config.renderAABBs, VisibilityOff: r.config.disableVisiblity, RenderDistance: r.config.renderDistance,
			Workers: r.config.workers, AverageMeshTimeMs: mesh,
		}
	}
	extent := r.targets.extent
	r.ui.paint(f, buildUI(r.font, extent.Width, extent.Height, scene, hud, r.viewMode, debug))
	f.stamp(stampEndUI, true)

	var readback *buffer
	if capture {
		if r.targets.canCopy {
			readback = r.recordReadback(f)
		} else {
			logf("the swapchain doesn't support TRANSFER_SRC; can't take a screenshot")
		}
	}
	f.stamp(stampEndFrame, true)
	if err := vk.EndCommandBuffer(cmd); err != nil {
		return nil, err
	}

	submit := vk.SubmitInfo{SType: vk.StructureTypeSubmitInfo, CommandBufferCount: 1, PCommandBuffers: &cmd}
	waitStage := uint32(vk.PipelineStageColorAttachmentOutput)
	if !r.targets.headless {
		submit.WaitSemaphoreCount = 1
		submit.PWaitSemaphores = &s.imageAvailable
		submit.PWaitDstStageMask = &waitStage
		submit.SignalSemaphoreCount = 1
		submit.PSignalSemaphores = &r.renderFinished[imageIndex]
	}
	if err := vk.QueueSubmit(g.queue, []vk.SubmitInfo{submit}, s.fence); err != nil {
		return nil, fmt.Errorf("submitting a frame: %w", err)
	}
	s.submitted = true

	var captured *image.NRGBA
	if readback != nil {
		if err := vk.WaitForFences(g.device, []vk.Fence{s.fence}, forever); err != nil {
			return nil, err
		}
		captured = r.finishReadback(readback)
		f.later(func() { g.destroyBuffer(readback) })
	}

	if !r.targets.headless {
		index := uint32(imageIndex)
		var result int32
		present := &vk.PresentInfoKHR{
			SType: vk.StructureTypePresentInfoKHR, WaitSemaphoreCount: 1, PWaitSemaphores: &r.renderFinished[imageIndex],
			SwapchainCount: 1, PSwapchains: &r.targets.swapchain, PImageIndices: &index, PResults: &result,
		}
		switch res := vk.QueuePresentKHR(g.queue, present); res {
		case vk.Success:
		case vk.SuboptimalKHR, vk.ErrorOutOfDateKHR:
			r.shouldRecreate = true
		default:
			return captured, fmt.Errorf("presenting: %w", vk.Result(res))
		}
	}
	return captured, nil
}

func (r *renderer) recordReadback(f *frame) *buffer {
	extent := r.targets.extent
	b := r.g.mustBuffer(uint64(extent.Width*extent.Height*4), vk.BufferUsageTransferDst, true)
	img := r.targets.colorImages[f.image]
	final := r.targets.finalLayout
	imageBarrier(f.cmd, img, vk.ImageAspectColor, 0, 1, final, vk.ImageLayoutTransferSrcOptimal,
		vk.AccessColorAttachmentWrite, vk.AccessTransferRead, vk.PipelineStageColorAttachmentOutput, vk.PipelineStageTransfer)
	vk.CmdCopyImageToBuffer(f.cmd, img, vk.ImageLayoutTransferSrcOptimal, b.handle, []vk.BufferImageCopy{{
		ImageSubresource: vk.ImageSubresourceLayers{AspectMask: vk.ImageAspectColor, LayerCount: 1},
		ImageExtent:      vk.Extent3D{Width: extent.Width, Height: extent.Height, Depth: 1},
	}})
	imageBarrier(f.cmd, img, vk.ImageAspectColor, 0, 1, vk.ImageLayoutTransferSrcOptimal, final,
		vk.AccessTransferRead, 0, vk.PipelineStageTransfer, vk.PipelineStageBottomOfPipe)
	return b
}

func (r *renderer) finishReadback(b *buffer) *image.NRGBA {
	extent := r.targets.extent
	img := image.NewNRGBA(image.Rect(0, 0, int(extent.Width), int(extent.Height)))
	copy(img.Pix, b.bytes())
	bgra := r.targets.format == vk.FormatB8G8R8A8Srgb || r.targets.format == vk.FormatB8G8R8A8Unorm
	for i := 0; i < len(img.Pix); i += 4 {
		if bgra {
			img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		}
		img.Pix[i+3] = 255
	}
	return img
}

func (r *renderer) destroy() {
	g := r.g
	_ = vk.DeviceWaitIdle(g.device)
	for i := range r.slots {
		s := &r.slots[i]
		for _, fn := range s.deletions {
			fn()
		}
		s.deletions = nil
		if s.fence != 0 {
			vk.DestroyFence(g.device, s.fence)
		}
		if s.imageAvailable != 0 {
			vk.DestroySemaphore(g.device, s.imageAvailable)
		}
		if s.queries != 0 {
			vk.DestroyQueryPool(g.device, s.queries)
		}
	}
	for _, s := range r.renderFinished {
		vk.DestroySemaphore(g.device, s)
	}
	if r.cmdPool != 0 {
		vk.DestroyCommandPool(g.device, r.cmdPool)
	}
	if r.ui != nil {
		r.ui.destroy()
	}
	if r.world != nil {
		r.world.destroy()
	}
	if r.entities != nil {
		r.entities.destroy()
	}
	if r.textures != nil {
		r.textures.destroy()
	}
	for _, b := range r.uniforms {
		g.destroyBuffer(b)
	}
	if r.targets != nil {
		r.targets.destroy()
	}
	g.destroy()
}

// uiRenderer draws the painter's triangles over the frame.
type uiRenderer struct {
	g            *gpu
	font         *texture
	pass         vk.RenderPass
	framebuffers []vk.Framebuffer
	setLayout    vk.DescriptorSetLayout
	pool         vk.DescriptorPool
	sets         []vk.DescriptorSet
	pipeLayout   vk.PipelineLayout
	pipeline     vk.Pipeline
	vertices     [framesInFlight]*buffer
	indices      [framesInFlight]*buffer
}

func newUIRenderer(g *gpu, t *targets, font *uiFont) (*uiRenderer, error) {
	tex, err := g.newTexture(font.Width, font.Height, vk.FormatR8G8B8A8Srgb, font.Pixels)
	if err != nil {
		return nil, err
	}
	u := &uiRenderer{g: g, font: tex}
	u.createPass(t)
	u.setLayout, u.pool, u.sets = descriptorSets(g, 1, binding(0, vk.DescriptorTypeCombinedImageSampler, vk.ShaderStageFragment))
	vk.UpdateDescriptorSets(g.device, []vk.WriteDescriptorSet{
		writeImage(u.sets[0], 0, vk.DescriptorTypeCombinedImageSampler, tex.sampler, tex.img.view, vk.ImageLayoutShaderReadOnlyOptimal),
	})
	u.pipeLayout = pipelineLayout(g, []vk.DescriptorSetLayout{u.setLayout}, []vk.PushConstantRange{{StageFlags: vk.ShaderStageVertex, Size: 8}})
	u.pipeline = createGraphicsPipeline(g, graphicsSpec{
		vert: shaders.UIVert, frag: shaders.UIFrag, layout: u.pipeLayout, pass: u.pass, stride: uint32(unsafe.Sizeof(UIVertex{})),
		attributes: []vk.VertexInputAttributeDescription{
			{Location: 0, Format: vk.FormatR32G32Sfloat, Offset: 0},
			{Location: 1, Format: vk.FormatR32G32Sfloat, Offset: 8},
			{Location: 2, Format: vk.FormatR8G8B8A8Unorm, Offset: 16},
		},
		topology: vk.TopologyTriangleList, polygon: vk.PolygonModeFill, cull: vk.CullModeNone,
		blend: &vk.PipelineColorBlendAttachmentState{
			BlendEnable: vk.True, SrcColorBlendFactor: vk.BlendFactorOne, DstColorBlendFactor: vk.BlendFactorOneMinusSrcAlpha,
			ColorBlendOp: vk.BlendOpAdd, SrcAlphaBlendFactor: vk.BlendFactorOneMinusDstAlpha, DstAlphaBlendFactor: vk.BlendFactorOne,
			AlphaBlendOp: vk.BlendOpAdd, ColorWriteMask: vk.ColorComponentRGBA,
		},
		depthCompare: vk.CompareOpAlways,
	})
	return u, nil
}

func (u *uiRenderer) createPass(t *targets) {
	u.pass = createRenderPass(u.g, passSpec{
		colorFormat: t.format, colorLoad: vk.AttachmentLoadOpLoad, colorInitial: vk.ImageLayoutColorAttachmentOptimal, colorFinal: t.finalLayout,
		externalDependency: true,
		dependency: vk.SubpassDependency{
			SrcSubpass: vk.SubpassExternal, DstSubpass: 0,
			SrcStageMask: vk.PipelineStageColorAttachmentOutput, DstStageMask: vk.PipelineStageColorAttachmentOutput,
			SrcAccessMask: vk.AccessColorAttachmentWrite, DstAccessMask: vk.AccessColorAttachmentRead | vk.AccessColorAttachmentWrite,
		},
	})
	u.framebuffers = t.framebuffers(u.pass, true)
}

func (u *uiRenderer) ensure(slot int, vertexBytes, indexBytes int) {
	g := u.g
	if b := u.vertices[slot]; b == nil || b.size < uint64(vertexBytes) {
		g.destroyBuffer(b)
		u.vertices[slot] = g.mustBuffer(uint64(max(vertexBytes*2, 64<<10)), vk.BufferUsageVertexBuffer, true)
	}
	if b := u.indices[slot]; b == nil || b.size < uint64(indexBytes) {
		g.destroyBuffer(b)
		u.indices[slot] = g.mustBuffer(uint64(max(indexBytes*2, 32<<10)), vk.BufferUsageIndexBuffer, true)
	}
}

func (u *uiRenderer) paint(f *frame, p *uiPainter) {
	extent := f.r.targets.extent
	vertexBytes, indexBytes := bytesOf(p.Vertices), bytesOf(p.Indices)
	u.ensure(f.slot, len(vertexBytes), len(indexBytes))
	copy(u.vertices[f.slot].bytes(), vertexBytes)
	copy(u.indices[f.slot].bytes(), indexBytes)

	beginPass(f.cmd, u.pass, u.framebuffers[f.image], extent, nil)
	if len(p.Indices) > 0 {
		vk.CmdBindPipeline(f.cmd, vk.PipelineBindPointGraphics, u.pipeline)
		vk.CmdBindDescriptorSets(f.cmd, vk.PipelineBindPointGraphics, u.pipeLayout, 0, u.sets)
		screen := [2]float32{float32(extent.Width), float32(extent.Height)}
		vk.CmdPushConstants(f.cmd, u.pipeLayout, vk.ShaderStageVertex, 0, unsafe.Pointer(&screen), 8)
		vk.CmdBindVertexBuffer(f.cmd, u.vertices[f.slot].handle, 0)
		vk.CmdBindIndexBuffer(f.cmd, u.indices[f.slot].handle, 0, vk.IndexTypeUint32)
		vk.CmdDrawIndexed(f.cmd, uint32(len(p.Indices)), 1, 0, 0, 0)
	}
	vk.CmdEndRenderPass(f.cmd)
}

func (u *uiRenderer) recreate(t *targets) {
	destroyFramebuffers(u.g, u.framebuffers)
	u.framebuffers = t.framebuffers(u.pass, true)
}

func (u *uiRenderer) destroy() {
	g := u.g
	destroyFramebuffers(g, u.framebuffers)
	vk.DestroyRenderPass(g.device, u.pass)
	vk.DestroyPipeline(g.device, u.pipeline)
	vk.DestroyPipelineLayout(g.device, u.pipeLayout)
	vk.DestroyDescriptorPool(g.device, u.pool)
	vk.DestroyDescriptorSetLayout(g.device, u.setLayout)
	for i := range u.vertices {
		g.destroyBuffer(u.vertices[i])
		g.destroyBuffer(u.indices[i])
	}
	g.destroyTexture(u.font)
}
