//go:build render

package render

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"unsafe"

	"azaleajs/internal/render/vk"
	"azaleajs/internal/render/window"
)

const framesInFlight = 2

const (
	deviceTypeIntegrated = 1
	deviceTypeDiscrete   = 2
	deviceTypeVirtual    = 3
)

type gpu struct {
	instance vk.Instance
	physical vk.PhysicalDevice
	device   vk.Device
	queue    vk.Queue
	family   uint32
	surface  vk.SurfaceKHR

	props    *vk.PhysicalDeviceProperties
	memProps *vk.PhysicalDeviceMemoryProperties

	fillModeNonSolid bool
	timestampsValid  bool

	alloc    *allocator
	oneTime  vk.CommandPool
	oneTimeM sync.Mutex
}

func newGPU(win window.Window, debug bool) (*gpu, error) {
	if err := vk.Load(); err != nil {
		return nil, err
	}
	var extensions, layers []string
	if win != nil {
		available, err := vk.EnumerateInstanceExtensions()
		if err != nil {
			return nil, err
		}
		for _, ext := range win.InstanceExtensions() {
			if !slices.Contains(available, ext) {
				return nil, fmt.Errorf("the Vulkan instance lacks %s", ext)
			}
			extensions = append(extensions, ext)
		}
	}
	if debug {
		available, _ := vk.EnumerateInstanceLayers()
		if slices.Contains(available, "VK_LAYER_KHRONOS_validation") {
			layers = append(layers, "VK_LAYER_KHRONOS_validation")
		} else {
			logf("AZALEAJS_RENDER_DEBUG: VK_LAYER_KHRONOS_validation isn't installed")
		}
	}

	app := &vk.ApplicationInfo{
		SType:            vk.StructureTypeApplicationInfo,
		PApplicationName: vk.CString("azaleajs"),
		PEngineName:      vk.CString("azaleajs"),
		APIVersion:       vk.MakeAPIVersion(0, 1, 1, 0),
	}
	info := &vk.InstanceCreateInfo{
		SType:                   vk.StructureTypeInstanceCreateInfo,
		PApplicationInfo:        app,
		EnabledLayerCount:       uint32(len(layers)),
		PPEnabledLayerNames:     vk.CStrings(layers),
		EnabledExtensionCount:   uint32(len(extensions)),
		PPEnabledExtensionNames: vk.CStrings(extensions),
	}
	instance, err := vk.CreateInstance(info, win != nil)
	if err != nil {
		return nil, fmt.Errorf("creating the Vulkan instance: %w", err)
	}
	g := &gpu{instance: instance}
	if win != nil {
		surface, err := win.CreateSurface(uintptr(instance), vk.GetInstanceProcAddr())
		if err != nil {
			vk.DestroyInstance(instance)
			return nil, err
		}
		g.surface = vk.SurfaceKHR(surface)
	}
	if err := g.pickDevice(); err != nil {
		g.destroy()
		return nil, err
	}
	g.alloc = newAllocator(g.device, g.memProps)
	g.oneTime, err = vk.CreateCommandPool(g.device, &vk.CommandPoolCreateInfo{
		SType: vk.StructureTypeCommandPoolCreateInfo, Flags: vk.CommandPoolCreateResetCommandBuffer, QueueFamilyIndex: g.family,
	})
	if err != nil {
		g.destroy()
		return nil, err
	}
	return g, nil
}

func (g *gpu) pickDevice() error {
	devices, err := vk.EnumeratePhysicalDevices(g.instance)
	if err != nil {
		return err
	}
	best, bestScore, bestFamily := vk.PhysicalDevice(0), -1, uint32(0)
	for _, device := range devices {
		family, ok := g.queueFamily(device)
		if !ok {
			continue
		}
		if g.surface != 0 {
			exts, err := vk.EnumerateDeviceExtensions(device)
			if err != nil || !slices.Contains(exts, "VK_KHR_swapchain") {
				continue
			}
		}
		score := 0
		switch vk.GetPhysicalDeviceProperties(device).DeviceType() {
		case deviceTypeDiscrete:
			score = 3
		case deviceTypeIntegrated:
			score = 2
		case deviceTypeVirtual:
			score = 1
		}
		if score > bestScore {
			best, bestScore, bestFamily = device, score, family
		}
	}
	if bestScore < 0 {
		return errors.New("no Vulkan device can draw and compute (and present, with a window)")
	}
	g.physical, g.family = best, bestFamily
	g.props = vk.GetPhysicalDeviceProperties(best)
	g.memProps = vk.GetPhysicalDeviceMemoryProperties(best)
	logf("rendering on %s", g.props.DeviceName())

	supported := vk.GetPhysicalDeviceFeatures(best)
	var enabled vk.PhysicalDeviceFeatures
	for _, feature := range []int{vk.FeatureFillModeNonSolid, vk.FeatureShaderSampledImageArrayDynamicIndex} {
		enabled[feature] = supported[feature]
	}
	g.fillModeNonSolid = enabled[vk.FeatureFillModeNonSolid] == vk.True
	families := vk.GetPhysicalDeviceQueueFamilyProperties(best)
	g.timestampsValid = families[g.family].TimestampValidBits > 0 && g.props.TimestampPeriod() > 0

	priority := float32(1)
	queueInfo := &vk.DeviceQueueCreateInfo{
		SType: vk.StructureTypeDeviceQueueCreateInfo, QueueFamilyIndex: g.family, QueueCount: 1, PQueuePriorities: &priority,
	}
	var extensions []string
	if g.surface != 0 {
		extensions = []string{"VK_KHR_swapchain"}
	}
	info := &vk.DeviceCreateInfo{
		SType:                   vk.StructureTypeDeviceCreateInfo,
		QueueCreateInfoCount:    1,
		PQueueCreateInfos:       queueInfo,
		EnabledExtensionCount:   uint32(len(extensions)),
		PPEnabledExtensionNames: vk.CStrings(extensions),
		PEnabledFeatures:        &enabled,
	}
	device, err := vk.CreateDevice(best, info, g.surface != 0)
	if err != nil {
		return fmt.Errorf("creating the Vulkan device: %w", err)
	}
	g.device = device
	g.queue = vk.GetDeviceQueue(device, g.family, 0)
	return nil
}

func (g *gpu) queueFamily(device vk.PhysicalDevice) (uint32, bool) {
	for i, family := range vk.GetPhysicalDeviceQueueFamilyProperties(device) {
		if family.QueueFlags&(vk.QueueGraphics|vk.QueueCompute) != vk.QueueGraphics|vk.QueueCompute {
			continue
		}
		if g.surface != 0 && !vk.GetPhysicalDeviceSurfaceSupportKHR(device, uint32(i), g.surface) {
			continue
		}
		return uint32(i), true
	}
	return 0, false
}

func (g *gpu) destroy() {
	if g.device != 0 {
		_ = vk.DeviceWaitIdle(g.device)
		if g.oneTime != 0 {
			vk.DestroyCommandPool(g.device, g.oneTime)
		}
		if g.alloc != nil {
			g.alloc.destroy()
		}
		vk.DestroyDevice(g.device)
	}
	if g.surface != 0 {
		vk.DestroySurfaceKHR(g.instance, g.surface)
	}
	vk.DestroyInstance(g.instance)
}

// submitNow records commands and waits for them, for uploads outside a frame.
func (g *gpu) submitNow(record func(cmd vk.CommandBuffer)) error {
	g.oneTimeM.Lock()
	defer g.oneTimeM.Unlock()
	cmds, err := vk.AllocateCommandBuffers(g.device, &vk.CommandBufferAllocateInfo{
		SType: vk.StructureTypeCommandBufferAllocateInfo, CommandPool: g.oneTime, Level: vk.CommandBufferLevelPrimary, CommandBufferCount: 1,
	})
	if err != nil {
		return err
	}
	defer vk.FreeCommandBuffers(g.device, g.oneTime, cmds)
	cmd := cmds[0]
	if err := vk.BeginCommandBuffer(cmd, &vk.CommandBufferBeginInfo{SType: vk.StructureTypeCommandBufferBeginInfo, Flags: vk.CommandBufferUsageOneTimeSubmit}); err != nil {
		return err
	}
	record(cmd)
	if err := vk.EndCommandBuffer(cmd); err != nil {
		return err
	}
	fence, err := vk.CreateFence(g.device, false)
	if err != nil {
		return err
	}
	defer vk.DestroyFence(g.device, fence)
	submit := vk.SubmitInfo{SType: vk.StructureTypeSubmitInfo, CommandBufferCount: 1, PCommandBuffers: &cmd}
	if err := vk.QueueSubmit(g.queue, []vk.SubmitInfo{submit}, fence); err != nil {
		return err
	}
	return vk.WaitForFences(g.device, []vk.Fence{fence}, ^uint64(0))
}

func (g *gpu) shader(spirv []byte) vk.ShaderModule {
	module, err := vk.CreateShaderModule(g.device, spirv)
	if err != nil {
		panic(fmt.Sprintf("creating a shader module: %v", err))
	}
	return module
}

type buffer struct {
	handle vk.Buffer
	mem    allocation
	size   uint64
}

func (b *buffer) bytes() []byte {
	return unsafe.Slice((*byte)(b.mem.mapped), b.size)
}

// newBuffer makes a buffer; host buffers are host-visible, coherent and stay mapped.
func (g *gpu) newBuffer(size uint64, usage uint32, host bool) (*buffer, error) {
	size = max(size, 4)
	handle, err := vk.CreateBuffer(g.device, &vk.BufferCreateInfo{SType: vk.StructureTypeBufferCreateInfo, Size: size, Usage: usage, SharingMode: vk.SharingModeExclusive})
	if err != nil {
		return nil, err
	}
	req := vk.GetBufferMemoryRequirements(g.device, handle)
	want := uint32(vk.MemoryPropertyDeviceLocal)
	if host {
		want = vk.MemoryPropertyHostVisible | vk.MemoryPropertyHostCoherent
	}
	mem, err := g.alloc.allocate(req, want, false)
	if err != nil {
		vk.DestroyBuffer(g.device, handle)
		return nil, err
	}
	if err := vk.BindBufferMemory(g.device, handle, mem.memory, mem.offset); err != nil {
		g.alloc.free(mem)
		vk.DestroyBuffer(g.device, handle)
		return nil, err
	}
	return &buffer{handle: handle, mem: mem, size: size}, nil
}

func (g *gpu) mustBuffer(size uint64, usage uint32, host bool) *buffer {
	b, err := g.newBuffer(size, usage, host)
	if err != nil {
		panic(fmt.Sprintf("creating a %d byte buffer: %v", size, err))
	}
	return b
}

func (g *gpu) destroyBuffer(b *buffer) {
	if b == nil {
		return
	}
	vk.DestroyBuffer(g.device, b.handle)
	g.alloc.free(b.mem)
}

// stagingWith is a host buffer holding data, for a copy recorded into a frame.
func (g *gpu) stagingWith(data []byte) *buffer {
	b := g.mustBuffer(uint64(len(data)), vk.BufferUsageTransferSrc, true)
	copy(b.bytes(), data)
	return b
}

type gpuImage struct {
	handle vk.Image
	view   vk.ImageView
	mem    allocation
	width  uint32
	height uint32
	format vk.Format
	mips   uint32
}

func (g *gpu) newImage(width, height, mips uint32, format vk.Format, usage, aspect uint32) (*gpuImage, error) {
	handle, err := vk.CreateImage(g.device, &vk.ImageCreateInfo{
		SType:       vk.StructureTypeImageCreateInfo,
		ImageType:   vk.ImageType2D,
		Format:      format,
		Extent:      vk.Extent3D{Width: width, Height: height, Depth: 1},
		MipLevels:   mips,
		ArrayLayers: 1,
		Samples:     vk.SampleCount1,
		Tiling:      vk.ImageTilingOptimal,
		Usage:       usage,
		SharingMode: vk.SharingModeExclusive,
	})
	if err != nil {
		return nil, err
	}
	req := vk.GetImageMemoryRequirements(g.device, handle)
	mem, err := g.alloc.allocate(req, vk.MemoryPropertyDeviceLocal, true)
	if err != nil {
		vk.DestroyImage(g.device, handle)
		return nil, err
	}
	if err := vk.BindImageMemory(g.device, handle, mem.memory, mem.offset); err != nil {
		g.alloc.free(mem)
		vk.DestroyImage(g.device, handle)
		return nil, err
	}
	img := &gpuImage{handle: handle, mem: mem, width: width, height: height, format: format, mips: mips}
	img.view, err = g.imageView(handle, format, aspect, 0, mips)
	if err != nil {
		g.destroyImage(img)
		return nil, err
	}
	return img, nil
}

func (g *gpu) imageView(handle vk.Image, format vk.Format, aspect, baseMip, mips uint32) (vk.ImageView, error) {
	return vk.CreateImageView(g.device, &vk.ImageViewCreateInfo{
		SType:            vk.StructureTypeImageViewCreateInfo,
		Image:            handle,
		ViewType:         vk.ImageViewType2D,
		Format:           format,
		SubresourceRange: vk.ImageSubresourceRange{AspectMask: aspect, BaseMipLevel: baseMip, LevelCount: mips, LayerCount: 1},
	})
}

func (g *gpu) destroyImage(img *gpuImage) {
	if img == nil {
		return
	}
	if img.view != 0 {
		vk.DestroyImageView(g.device, img.view)
	}
	vk.DestroyImage(g.device, img.handle)
	g.alloc.free(img.mem)
}

func (g *gpu) nearestSampler(maxLod float32) vk.Sampler {
	sampler, err := vk.CreateSampler(g.device, &vk.SamplerCreateInfo{
		SType:        vk.StructureTypeSamplerCreateInfo,
		MagFilter:    vk.FilterNearest,
		MinFilter:    vk.FilterNearest,
		MipmapMode:   vk.SamplerMipmapModeNearest,
		AddressModeU: vk.SamplerAddressClampToEdge,
		AddressModeV: vk.SamplerAddressClampToEdge,
		AddressModeW: vk.SamplerAddressClampToEdge,
		MaxLod:       maxLod,
	})
	if err != nil {
		panic(fmt.Sprintf("creating a sampler: %v", err))
	}
	return sampler
}

// texture is a sampled RGBA image with its own sampler.
type texture struct {
	img     *gpuImage
	sampler vk.Sampler
}

// newTexture uploads RGBA8 pixels and leaves the image ready to sample.
func (g *gpu) newTexture(width, height uint32, format vk.Format, pixels []byte) (*texture, error) {
	img, err := g.newImage(width, height, 1, format, vk.ImageUsageSampled|vk.ImageUsageTransferDst, vk.ImageAspectColor)
	if err != nil {
		return nil, err
	}
	staging := g.stagingWith(pixels)
	defer g.destroyBuffer(staging)
	err = g.submitNow(func(cmd vk.CommandBuffer) {
		imageBarrier(cmd, img.handle, vk.ImageAspectColor, 0, 1, vk.ImageLayoutUndefined, vk.ImageLayoutTransferDstOptimal,
			0, vk.AccessTransferWrite, vk.PipelineStageTopOfPipe, vk.PipelineStageTransfer)
		vk.CmdCopyBufferToImage(cmd, staging.handle, img.handle, vk.ImageLayoutTransferDstOptimal, []vk.BufferImageCopy{{
			ImageSubresource: vk.ImageSubresourceLayers{AspectMask: vk.ImageAspectColor, LayerCount: 1},
			ImageExtent:      vk.Extent3D{Width: width, Height: height, Depth: 1},
		}})
		imageBarrier(cmd, img.handle, vk.ImageAspectColor, 0, 1, vk.ImageLayoutTransferDstOptimal, vk.ImageLayoutShaderReadOnlyOptimal,
			vk.AccessTransferWrite, vk.AccessShaderRead, vk.PipelineStageTransfer, vk.PipelineStageFragmentShader)
	})
	if err != nil {
		g.destroyImage(img)
		return nil, err
	}
	return &texture{img: img, sampler: g.nearestSampler(0)}, nil
}

func (g *gpu) destroyTexture(t *texture) {
	if t == nil {
		return
	}
	vk.DestroySampler(g.device, t.sampler)
	g.destroyImage(t.img)
}

func imageBarrier(cmd vk.CommandBuffer, img vk.Image, aspect, baseMip, mips, oldLayout, newLayout, srcAccess, dstAccess, srcStage, dstStage uint32) {
	vk.CmdPipelineBarrier(cmd, srcStage, dstStage, 0, nil, []vk.ImageMemoryBarrier{{
		SType:               vk.StructureTypeImageMemoryBarrier,
		SrcAccessMask:       srcAccess,
		DstAccessMask:       dstAccess,
		OldLayout:           oldLayout,
		NewLayout:           newLayout,
		SrcQueueFamilyIndex: vk.QueueFamilyIgnored,
		DstQueueFamilyIndex: vk.QueueFamilyIgnored,
		Image:               img,
		SubresourceRange:    vk.ImageSubresourceRange{AspectMask: aspect, BaseMipLevel: baseMip, LevelCount: mips, LayerCount: 1},
	}})
}

func bufferBarrier(cmd vk.CommandBuffer, buffers []vk.Buffer, srcAccess, dstAccess, srcStage, dstStage uint32) {
	if len(buffers) == 0 {
		return
	}
	barriers := make([]vk.BufferMemoryBarrier, len(buffers))
	for i, b := range buffers {
		barriers[i] = vk.BufferMemoryBarrier{
			SType:               vk.StructureTypeBufferMemoryBarrier,
			SrcAccessMask:       srcAccess,
			DstAccessMask:       dstAccess,
			SrcQueueFamilyIndex: vk.QueueFamilyIgnored,
			DstQueueFamilyIndex: vk.QueueFamilyIgnored,
			Buffer:              b,
			Size:                vk.WholeSize,
		}
	}
	vk.CmdPipelineBarrier(cmd, srcStage, dstStage, 0, barriers, nil)
}

func bytesOf[T any](values []T) []byte {
	if len(values) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&values[0])), len(values)*int(unsafe.Sizeof(values[0])))
}
