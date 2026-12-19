//go:build render

package render

import (
	"fmt"
	"math/bits"

	"azaleajs/internal/render/vk"
)

const depthFormat = vk.FormatD32Sfloat

// targets are the images a frame draws into: the swapchain's, or with no window our own colour images (one per
// frame in flight, so the frame slot index is the image index). Each image has its depth image and HiZ pyramid.
type targets struct {
	g         *gpu
	swapchain vk.SwapchainKHR
	headless  bool

	format      vk.Format
	extent      vk.Extent2D
	canCopy     bool
	finalLayout uint32

	colorImages []vk.Image
	colorViews  []vk.ImageView
	offscreen   []*gpuImage
	depth       []*gpuImage
	pyramids    []*hizPyramid
}

type hizPyramid struct {
	img      *gpuImage
	sampler  vk.Sampler
	mipViews []vk.ImageView
}

func newTargets(g *gpu, width, height uint32) (*targets, error) {
	t := &targets{g: g, headless: g.surface == 0}
	if err := t.create(width, height); err != nil {
		t.destroy()
		return nil, err
	}
	return t, nil
}

func (t *targets) count() int { return len(t.colorImages) }

func (t *targets) srgb() bool {
	return t.format == vk.FormatB8G8R8A8Srgb || t.format == vk.FormatR8G8B8A8Srgb
}

func (t *targets) create(width, height uint32) error {
	if t.headless {
		t.format = vk.FormatB8G8R8A8Srgb
		t.extent = vk.Extent2D{Width: width, Height: height}
		t.canCopy = true
		t.finalLayout = vk.ImageLayoutTransferSrcOptimal
		for range framesInFlight {
			img, err := t.g.newImage(width, height, 1, t.format, vk.ImageUsageColorAttachment|vk.ImageUsageTransferSrc, vk.ImageAspectColor)
			if err != nil {
				return err
			}
			t.offscreen = append(t.offscreen, img)
			t.colorImages = append(t.colorImages, img.handle)
			t.colorViews = append(t.colorViews, img.view)
		}
	} else if err := t.createSwapchain(width, height); err != nil {
		return err
	}
	for range t.colorImages {
		depth, err := t.g.newImage(t.extent.Width, t.extent.Height, 1, depthFormat, vk.ImageUsageDepthStencilAttachment|vk.ImageUsageSampled, vk.ImageAspectDepth)
		if err != nil {
			return err
		}
		t.depth = append(t.depth, depth)
		pyramid, err := t.newPyramid()
		if err != nil {
			return err
		}
		t.pyramids = append(t.pyramids, pyramid)
	}
	return nil
}

func (t *targets) createSwapchain(width, height uint32) error {
	g := t.g
	caps, err := vk.GetPhysicalDeviceSurfaceCapabilitiesKHR(g.physical, g.surface)
	if err != nil {
		return err
	}
	formats, err := vk.GetPhysicalDeviceSurfaceFormatsKHR(g.physical, g.surface)
	if err != nil || len(formats) == 0 {
		return fmt.Errorf("the surface has no formats: %v", err)
	}
	chosen := formats[0]
	for _, f := range formats {
		if f.Format == vk.FormatB8G8R8A8Srgb && f.ColorSpace == 0 {
			chosen = f
			break
		}
	}
	modes, _ := vk.GetPhysicalDeviceSurfacePresentModesKHR(g.physical, g.surface)
	mode := uint32(vk.PresentModeFifoKHR)
	for _, m := range modes {
		if m == vk.PresentModeMailboxKHR {
			mode = m
		}
	}
	extent := caps.CurrentExtent
	if extent.Width == ^uint32(0) {
		extent = vk.Extent2D{
			Width:  min(max(width, caps.MinImageExtent.Width), caps.MaxImageExtent.Width),
			Height: min(max(height, caps.MinImageExtent.Height), caps.MaxImageExtent.Height),
		}
	}
	count := caps.MinImageCount + 1
	if caps.MaxImageCount > 0 {
		count = min(count, caps.MaxImageCount)
	}
	usage := uint32(vk.ImageUsageColorAttachment)
	t.canCopy = caps.SupportedUsageFlags&vk.ImageUsageTransferSrc != 0
	if t.canCopy {
		usage |= vk.ImageUsageTransferSrc
	}
	old := t.swapchain
	swapchain, err := vk.CreateSwapchainKHR(g.device, &vk.SwapchainCreateInfoKHR{
		SType:            vk.StructureTypeSwapchainCreateInfoKHR,
		Surface:          g.surface,
		MinImageCount:    count,
		ImageFormat:      chosen.Format,
		ImageColorSpace:  chosen.ColorSpace,
		ImageExtent:      extent,
		ImageArrayLayers: 1,
		ImageUsage:       usage,
		ImageSharingMode: vk.SharingModeExclusive,
		PreTransform:     caps.CurrentTransform,
		CompositeAlpha:   vk.CompositeAlphaOpaqueKHR,
		PresentMode:      mode,
		Clipped:          vk.True,
		OldSwapchain:     old,
	})
	if err != nil {
		return fmt.Errorf("creating the swapchain: %w", err)
	}
	if old != 0 {
		vk.DestroySwapchainKHR(g.device, old)
	}
	t.swapchain = swapchain
	t.format = chosen.Format
	t.extent = extent
	t.finalLayout = vk.ImageLayoutPresentSrcKHR
	images, err := vk.GetSwapchainImagesKHR(g.device, swapchain)
	if err != nil {
		return err
	}
	for _, img := range images {
		view, err := g.imageView(img, t.format, vk.ImageAspectColor, 0, 1)
		if err != nil {
			return err
		}
		t.colorImages = append(t.colorImages, img)
		t.colorViews = append(t.colorViews, view)
	}
	return nil
}

func (t *targets) newPyramid() (*hizPyramid, error) {
	w, h := t.extent.Width, t.extent.Height
	mips := uint32(bits.Len32(max(w, h, 1)))
	img, err := t.g.newImage(w, h, mips, vk.FormatR32Sfloat, vk.ImageUsageStorage|vk.ImageUsageSampled|vk.ImageUsageTransferDst, vk.ImageAspectColor)
	if err != nil {
		return nil, err
	}
	p := &hizPyramid{img: img, sampler: t.g.nearestSampler(float32(mips))}
	for level := range mips {
		view, err := t.g.imageView(img.handle, vk.FormatR32Sfloat, vk.ImageAspectColor, level, 1)
		if err != nil {
			return nil, err
		}
		p.mipViews = append(p.mipViews, view)
	}
	return p, nil
}

// recreate keeps the swapchain handle for OldSwapchain and replaces everything else.
func (t *targets) recreate(width, height uint32) error {
	t.destroyImages()
	return t.create(width, height)
}

func (t *targets) destroyImages() {
	g := t.g
	for _, p := range t.pyramids {
		for _, v := range p.mipViews {
			vk.DestroyImageView(g.device, v)
		}
		vk.DestroySampler(g.device, p.sampler)
		g.destroyImage(p.img)
	}
	for _, d := range t.depth {
		g.destroyImage(d)
	}
	if t.headless {
		for _, img := range t.offscreen {
			g.destroyImage(img)
		}
	} else {
		for _, v := range t.colorViews {
			vk.DestroyImageView(g.device, v)
		}
	}
	t.pyramids, t.depth, t.offscreen, t.colorImages, t.colorViews = nil, nil, nil, nil, nil
}

func (t *targets) destroy() {
	t.destroyImages()
	if t.swapchain != 0 {
		vk.DestroySwapchainKHR(t.g.device, t.swapchain)
		t.swapchain = 0
	}
}

// framebuffers makes one framebuffer per image, with the depth image unless colorOnly.
func (t *targets) framebuffers(pass vk.RenderPass, colorOnly bool) []vk.Framebuffer {
	out := make([]vk.Framebuffer, len(t.colorViews))
	for i, view := range t.colorViews {
		attachments := []vk.ImageView{view}
		if !colorOnly {
			attachments = append(attachments, t.depth[i].view)
		}
		fb, err := vk.CreateFramebuffer(t.g.device, &vk.FramebufferCreateInfo{
			SType:           vk.StructureTypeFramebufferCreateInfo,
			RenderPass:      pass,
			AttachmentCount: uint32(len(attachments)),
			PAttachments:    &attachments[0],
			Width:           t.extent.Width,
			Height:          t.extent.Height,
			Layers:          1,
		})
		if err != nil {
			panic(fmt.Sprintf("creating a framebuffer: %v", err))
		}
		out[i] = fb
	}
	return out
}

func destroyFramebuffers(g *gpu, fbs []vk.Framebuffer) {
	for _, fb := range fbs {
		vk.DestroyFramebuffer(g.device, fb)
	}
}

type passSpec struct {
	colorFormat        vk.Format
	colorLoad          uint32
	colorInitial       uint32
	colorFinal         uint32
	withDepth          bool
	depthLoad          uint32
	depthInitial       uint32
	depthFinal         uint32
	dependency         vk.SubpassDependency
	externalDependency bool
}

func createRenderPass(g *gpu, spec passSpec) vk.RenderPass {
	attachments := []vk.AttachmentDescription{{
		Format:         spec.colorFormat,
		Samples:        vk.SampleCount1,
		LoadOp:         spec.colorLoad,
		StoreOp:        vk.AttachmentStoreOpStore,
		StencilLoadOp:  vk.AttachmentLoadOpDontCare,
		StencilStoreOp: vk.AttachmentStoreOpDontCare,
		InitialLayout:  spec.colorInitial,
		FinalLayout:    spec.colorFinal,
	}}
	colorRef := vk.AttachmentReference{Attachment: 0, Layout: vk.ImageLayoutColorAttachmentOptimal}
	subpass := vk.SubpassDescription{PipelineBindPoint: vk.PipelineBindPointGraphics, ColorAttachmentCount: 1, PColorAttachments: &colorRef}
	if spec.withDepth {
		attachments = append(attachments, vk.AttachmentDescription{
			Format:         depthFormat,
			Samples:        vk.SampleCount1,
			LoadOp:         spec.depthLoad,
			StoreOp:        vk.AttachmentStoreOpStore,
			StencilLoadOp:  vk.AttachmentLoadOpDontCare,
			StencilStoreOp: vk.AttachmentStoreOpDontCare,
			InitialLayout:  spec.depthInitial,
			FinalLayout:    spec.depthFinal,
		})
		subpass.PDepthStencilAttachment = &vk.AttachmentReference{Attachment: 1, Layout: vk.ImageLayoutDepthStencilAttachmentOptimal}
	}
	info := &vk.RenderPassCreateInfo{
		SType:           vk.StructureTypeRenderPassCreateInfo,
		AttachmentCount: uint32(len(attachments)),
		PAttachments:    &attachments[0],
		SubpassCount:    1,
		PSubpasses:      &subpass,
	}
	if spec.externalDependency {
		dep := spec.dependency
		info.DependencyCount = 1
		info.PDependencies = &dep
	}
	pass, err := vk.CreateRenderPass(g.device, info)
	if err != nil {
		panic(fmt.Sprintf("creating a render pass: %v", err))
	}
	return pass
}

func beginPass(cmd vk.CommandBuffer, pass vk.RenderPass, fb vk.Framebuffer, extent vk.Extent2D, clears []vk.ClearValue) {
	info := &vk.RenderPassBeginInfo{
		SType:           vk.StructureTypeRenderPassBeginInfo,
		RenderPass:      pass,
		Framebuffer:     fb,
		RenderArea:      vk.Rect2D{Extent: extent},
		ClearValueCount: uint32(len(clears)),
	}
	if len(clears) > 0 {
		info.PClearValues = &clears[0]
	}
	vk.CmdBeginRenderPass(cmd, info)
	vk.CmdSetViewport(cmd, vk.Viewport{Width: float32(extent.Width), Height: float32(extent.Height), MaxDepth: 1})
	vk.CmdSetScissor(cmd, vk.Rect2D{Extent: extent})
}
