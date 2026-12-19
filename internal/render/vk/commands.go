//go:build render

package vk

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Result is a failed VkResult.
type Result int32

var resultNames = map[Result]string{
	-1:                "VK_ERROR_OUT_OF_HOST_MEMORY",
	-2:                "VK_ERROR_OUT_OF_DEVICE_MEMORY",
	-3:                "VK_ERROR_INITIALIZATION_FAILED",
	-4:                "VK_ERROR_DEVICE_LOST",
	-5:                "VK_ERROR_MEMORY_MAP_FAILED",
	-6:                "VK_ERROR_LAYER_NOT_PRESENT",
	-7:                "VK_ERROR_EXTENSION_NOT_PRESENT",
	-8:                "VK_ERROR_FEATURE_NOT_PRESENT",
	-9:                "VK_ERROR_INCOMPATIBLE_DRIVER",
	-1000000000:       "VK_ERROR_SURFACE_LOST_KHR",
	ErrorOutOfDateKHR: "VK_ERROR_OUT_OF_DATE_KHR",
}

func (r Result) Error() string {
	if name, ok := resultNames[r]; ok {
		return name
	}
	return fmt.Sprintf("VkResult %d", int32(r))
}

func check(r uintptr) error {
	if code := int32(r); code < 0 {
		return Result(code)
	}
	return nil
}

var (
	loadOnce            sync.Once
	loadErr             error
	getInstanceProcAddr uintptr
)

// Load opens the Vulkan loader (libvulkan.so.1, vulkan-1.dll or libvulkan.1.dylib; AZALEAJS_VULKAN_LIBRARY overrides).
func Load() error {
	loadOnce.Do(func() {
		getInstanceProcAddr, loadErr = openLoader()
		if loadErr == nil {
			loadErr = loadCommands(&fn.globalCommands, "loader", 0, procAddr)
		}
	})
	return loadErr
}

// GetInstanceProcAddr is vkGetInstanceProcAddr, for code that loads its own commands (window surfaces).
func GetInstanceProcAddr() uintptr { return getInstanceProcAddr }

func CString(s string) *byte {
	b := append([]byte(s), 0)
	return &b[0]
}

// CStrings is a C array of C strings; nil for an empty list.
func CStrings(list []string) **byte {
	if len(list) == 0 {
		return nil
	}
	pointers := make([]*byte, len(list))
	for i, s := range list {
		pointers[i] = CString(s)
	}
	return &pointers[0]
}

func procAddr(instance uintptr, name string) uintptr {
	r, _, _ := purego.SyscallN(getInstanceProcAddr, instance, uintptr(unsafe.Pointer(CString(name))))
	return r
}

func deviceProcAddr(device uintptr, name string) uintptr {
	r, _, _ := purego.SyscallN(fn.GetDeviceProcAddr, device, uintptr(unsafe.Pointer(CString(name))))
	return r
}

// Each command table field holds the address of the command named "vk" + the field's name.
type globalCommands struct {
	CreateInstance, EnumerateInstanceExtensionProperties, EnumerateInstanceLayerProperties uintptr
}

type instanceCommands struct {
	DestroyInstance, EnumeratePhysicalDevices, GetPhysicalDeviceProperties, GetPhysicalDeviceFeatures          uintptr
	GetPhysicalDeviceQueueFamilyProperties, GetPhysicalDeviceMemoryProperties, CreateDevice, GetDeviceProcAddr uintptr
	EnumerateDeviceExtensionProperties                                                                         uintptr
}

type surfaceCommands struct {
	DestroySurfaceKHR, GetPhysicalDeviceSurfaceSupportKHR, GetPhysicalDeviceSurfaceCapabilitiesKHR uintptr
	GetPhysicalDeviceSurfaceFormatsKHR, GetPhysicalDeviceSurfacePresentModesKHR                    uintptr
}

type swapchainCommands struct {
	QueuePresentKHR, CreateSwapchainKHR, DestroySwapchainKHR, GetSwapchainImagesKHR, AcquireNextImageKHR uintptr
}

type deviceCommands struct {
	DestroyDevice, GetDeviceQueue, DeviceWaitIdle, QueueWaitIdle, QueueSubmit                                    uintptr
	CreateCommandPool, DestroyCommandPool, AllocateCommandBuffers, FreeCommandBuffers                            uintptr
	BeginCommandBuffer, EndCommandBuffer, ResetCommandBuffer                                                     uintptr
	CreateFence, DestroyFence, WaitForFences, ResetFences, CreateSemaphore, DestroySemaphore                     uintptr
	CreateBuffer, DestroyBuffer, GetBufferMemoryRequirements, BindBufferMemory                                   uintptr
	CreateImage, DestroyImage, GetImageMemoryRequirements, BindImageMemory                                       uintptr
	AllocateMemory, FreeMemory, MapMemory, UnmapMemory                                                           uintptr
	CreateImageView, DestroyImageView, CreateSampler, DestroySampler, CreateShaderModule, DestroyShaderModule    uintptr
	CreateDescriptorSetLayout, DestroyDescriptorSetLayout, CreateDescriptorPool, DestroyDescriptorPool           uintptr
	AllocateDescriptorSets, UpdateDescriptorSets, CreatePipelineLayout, DestroyPipelineLayout                    uintptr
	CreateGraphicsPipelines, CreateComputePipelines, DestroyPipeline, CreateRenderPass, DestroyRenderPass        uintptr
	CreateFramebuffer, DestroyFramebuffer, CreateQueryPool, DestroyQueryPool, GetQueryPoolResults                uintptr
	CmdResetQueryPool, CmdWriteTimestamp, CmdBeginRenderPass, CmdEndRenderPass, CmdBindPipeline                  uintptr
	CmdBindDescriptorSets, CmdBindVertexBuffers, CmdBindIndexBuffer, CmdDraw, CmdDrawIndexed, CmdDispatch        uintptr
	CmdPipelineBarrier, CmdCopyBuffer, CmdFillBuffer, CmdCopyBufferToImage, CmdCopyImageToBuffer, CmdSetViewport uintptr
	CmdSetScissor, CmdPushConstants                                                                              uintptr
}

var fn struct {
	globalCommands
	instanceCommands
	surfaceCommands
	swapchainCommands
	deviceCommands
}

// loadCommands looks up every command of table; a missing one is an error unless owner is "".
func loadCommands(table any, owner string, handle uintptr, lookup func(uintptr, string) uintptr) error {
	fields := reflect.ValueOf(table).Elem()
	for i := range fields.NumField() {
		name := "vk" + fields.Type().Field(i).Name
		address := lookup(handle, name)
		fields.Field(i).SetUint(uint64(address))
		if address == 0 && owner != "" {
			return fmt.Errorf("the Vulkan %s has no %s", owner, name)
		}
	}
	return nil
}

// enumerate is Vulkan's two-call idiom: call once for the count, then again to fill that many items.
func enumerate[T any](call func(count *uint32, items *T) uintptr) ([]T, error) {
	var count uint32
	if err := check(call(&count, nil)); err != nil {
		return nil, err
	}
	items := make([]T, count+1)
	err := check(call(&count, &items[0]))
	return items[:count], err
}

func extensionNames(properties []ExtensionProperties, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	names := make([]string, len(properties))
	for i := range properties {
		names[i] = zeroTerminated(properties[i].ExtensionName[:])
	}
	return names, nil
}

func zeroTerminated(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return string(b[:i])
	}
	return string(b)
}

// create calls a vkCreate* command taking the device, an info struct and allocation callbacks.
func create[H ~uint64, I any](command uintptr, device Device, info *I) (H, error) {
	var handle H
	r, _, _ := purego.SyscallN(command, uintptr(device), uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&handle)))
	return handle, check(r)
}

// destroy calls a vkDestroy* (or vkFree*) command taking the device, the handle and allocation callbacks.
func destroy[H ~uint64](command uintptr, device Device, handle H) {
	purego.SyscallN(command, uintptr(device), uintptr(handle), 0)
}

func EnumerateInstanceExtensions() ([]string, error) {
	return extensionNames(enumerate(func(count *uint32, items *ExtensionProperties) uintptr {
		r, _, _ := purego.SyscallN(fn.EnumerateInstanceExtensionProperties, 0, uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	}))
}

func EnumerateInstanceLayers() ([]string, error) {
	properties, err := enumerate(func(count *uint32, items *LayerProperties) uintptr {
		r, _, _ := purego.SyscallN(fn.EnumerateInstanceLayerProperties, uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, len(properties))
	for i := range properties {
		names[i] = zeroTerminated(properties[i].LayerName[:])
	}
	return names, nil
}

// CreateInstance creates the instance and loads its commands; surface commands are loaded when withSurface is set.
func CreateInstance(info *InstanceCreateInfo, withSurface bool) (Instance, error) {
	var instance Instance
	r, _, _ := purego.SyscallN(fn.CreateInstance, uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&instance)))
	if err := check(r); err != nil {
		return 0, err
	}
	if err := loadCommands(&fn.instanceCommands, "instance", uintptr(instance), procAddr); err != nil {
		return 0, err
	}
	surfaceOwner := ""
	if withSurface {
		surfaceOwner = "instance"
	}
	if err := loadCommands(&fn.surfaceCommands, surfaceOwner, uintptr(instance), procAddr); err != nil {
		return 0, err
	}
	return instance, nil
}

func DestroyInstance(instance Instance) {
	purego.SyscallN(fn.DestroyInstance, uintptr(instance), 0)
}

func EnumeratePhysicalDevices(instance Instance) ([]PhysicalDevice, error) {
	return enumerate(func(count *uint32, items *PhysicalDevice) uintptr {
		r, _, _ := purego.SyscallN(fn.EnumeratePhysicalDevices, uintptr(instance), uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	})
}

func GetPhysicalDeviceProperties(device PhysicalDevice) *PhysicalDeviceProperties {
	properties := new(PhysicalDeviceProperties)
	purego.SyscallN(fn.GetPhysicalDeviceProperties, uintptr(device), uintptr(unsafe.Pointer(properties)))
	return properties
}

func GetPhysicalDeviceFeatures(device PhysicalDevice) *PhysicalDeviceFeatures {
	features := new(PhysicalDeviceFeatures)
	purego.SyscallN(fn.GetPhysicalDeviceFeatures, uintptr(device), uintptr(unsafe.Pointer(features)))
	return features
}

func GetPhysicalDeviceQueueFamilyProperties(device PhysicalDevice) []QueueFamilyProperties {
	families, _ := enumerate(func(count *uint32, items *QueueFamilyProperties) uintptr {
		purego.SyscallN(fn.GetPhysicalDeviceQueueFamilyProperties, uintptr(device), uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return 0
	})
	return families
}

func GetPhysicalDeviceMemoryProperties(device PhysicalDevice) *PhysicalDeviceMemoryProperties {
	properties := new(PhysicalDeviceMemoryProperties)
	purego.SyscallN(fn.GetPhysicalDeviceMemoryProperties, uintptr(device), uintptr(unsafe.Pointer(properties)))
	return properties
}

func EnumerateDeviceExtensions(device PhysicalDevice) ([]string, error) {
	return extensionNames(enumerate(func(count *uint32, items *ExtensionProperties) uintptr {
		r, _, _ := purego.SyscallN(fn.EnumerateDeviceExtensionProperties, uintptr(device), 0, uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	}))
}

// CreateDevice creates the device and loads its commands (and the swapchain's when withSwapchain is set).
func CreateDevice(physical PhysicalDevice, info *DeviceCreateInfo, withSwapchain bool) (Device, error) {
	var device Device
	r, _, _ := purego.SyscallN(fn.CreateDevice, uintptr(physical), uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&device)))
	if err := check(r); err != nil {
		return 0, err
	}
	if err := loadCommands(&fn.deviceCommands, "device", uintptr(device), deviceProcAddr); err != nil {
		return 0, err
	}
	if withSwapchain {
		if err := loadCommands(&fn.swapchainCommands, "device", uintptr(device), deviceProcAddr); err != nil {
			return 0, err
		}
	}
	return device, nil
}

func DestroyDevice(device Device) { purego.SyscallN(fn.DestroyDevice, uintptr(device), 0) }

func GetDeviceQueue(device Device, family, index uint32) Queue {
	var queue Queue
	purego.SyscallN(fn.GetDeviceQueue, uintptr(device), uintptr(family), uintptr(index), uintptr(unsafe.Pointer(&queue)))
	return queue
}

func DeviceWaitIdle(device Device) error {
	r, _, _ := purego.SyscallN(fn.DeviceWaitIdle, uintptr(device))
	return check(r)
}

func QueueWaitIdle(queue Queue) error {
	r, _, _ := purego.SyscallN(fn.QueueWaitIdle, uintptr(queue))
	return check(r)
}

func QueueSubmit(queue Queue, submits []SubmitInfo, fence Fence) error {
	r, _, _ := purego.SyscallN(fn.QueueSubmit, uintptr(queue), uintptr(len(submits)), uintptr(unsafe.Pointer(&submits[0])), uintptr(fence))
	return check(r)
}

// QueuePresentKHR returns the raw VkResult so callers can tell SUBOPTIMAL and OUT_OF_DATE apart.
func QueuePresentKHR(queue Queue, info *PresentInfoKHR) int32 {
	r, _, _ := purego.SyscallN(fn.QueuePresentKHR, uintptr(queue), uintptr(unsafe.Pointer(info)))
	return int32(r)
}

func DestroySurfaceKHR(instance Instance, surface SurfaceKHR) {
	purego.SyscallN(fn.DestroySurfaceKHR, uintptr(instance), uintptr(surface), 0)
}

func GetPhysicalDeviceSurfaceSupportKHR(device PhysicalDevice, family uint32, surface SurfaceKHR) bool {
	var supported Bool32
	r, _, _ := purego.SyscallN(fn.GetPhysicalDeviceSurfaceSupportKHR, uintptr(device), uintptr(family), uintptr(surface), uintptr(unsafe.Pointer(&supported)))
	return check(r) == nil && supported == True
}

func GetPhysicalDeviceSurfaceCapabilitiesKHR(device PhysicalDevice, surface SurfaceKHR) (SurfaceCapabilitiesKHR, error) {
	var capabilities SurfaceCapabilitiesKHR
	r, _, _ := purego.SyscallN(fn.GetPhysicalDeviceSurfaceCapabilitiesKHR, uintptr(device), uintptr(surface), uintptr(unsafe.Pointer(&capabilities)))
	return capabilities, check(r)
}

func GetPhysicalDeviceSurfaceFormatsKHR(device PhysicalDevice, surface SurfaceKHR) ([]SurfaceFormatKHR, error) {
	return enumerate(func(count *uint32, items *SurfaceFormatKHR) uintptr {
		r, _, _ := purego.SyscallN(fn.GetPhysicalDeviceSurfaceFormatsKHR, uintptr(device), uintptr(surface), uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	})
}

func GetPhysicalDeviceSurfacePresentModesKHR(device PhysicalDevice, surface SurfaceKHR) ([]uint32, error) {
	return enumerate(func(count *uint32, items *uint32) uintptr {
		r, _, _ := purego.SyscallN(fn.GetPhysicalDeviceSurfacePresentModesKHR, uintptr(device), uintptr(surface), uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	})
}

func CreateSwapchainKHR(device Device, info *SwapchainCreateInfoKHR) (SwapchainKHR, error) {
	return create[SwapchainKHR](fn.CreateSwapchainKHR, device, info)
}

func DestroySwapchainKHR(device Device, swapchain SwapchainKHR) {
	destroy(fn.DestroySwapchainKHR, device, swapchain)
}

func GetSwapchainImagesKHR(device Device, swapchain SwapchainKHR) ([]Image, error) {
	return enumerate(func(count *uint32, items *Image) uintptr {
		r, _, _ := purego.SyscallN(fn.GetSwapchainImagesKHR, uintptr(device), uintptr(swapchain), uintptr(unsafe.Pointer(count)), uintptr(unsafe.Pointer(items)))
		return r
	})
}

// AcquireNextImageKHR returns the image index and the raw VkResult.
func AcquireNextImageKHR(device Device, swapchain SwapchainKHR, timeout uint64, semaphore Semaphore, fence Fence) (uint32, int32) {
	var index uint32
	r, _, _ := purego.SyscallN(fn.AcquireNextImageKHR, uintptr(device), uintptr(swapchain), uintptr(timeout), uintptr(semaphore), uintptr(fence), uintptr(unsafe.Pointer(&index)))
	return index, int32(r)
}

func CreateCommandPool(device Device, info *CommandPoolCreateInfo) (CommandPool, error) {
	return create[CommandPool](fn.CreateCommandPool, device, info)
}

func DestroyCommandPool(device Device, pool CommandPool) {
	destroy(fn.DestroyCommandPool, device, pool)
}

func AllocateCommandBuffers(device Device, info *CommandBufferAllocateInfo) ([]CommandBuffer, error) {
	buffers := make([]CommandBuffer, info.CommandBufferCount)
	r, _, _ := purego.SyscallN(fn.AllocateCommandBuffers, uintptr(device), uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&buffers[0])))
	return buffers, check(r)
}

func FreeCommandBuffers(device Device, pool CommandPool, buffers []CommandBuffer) {
	purego.SyscallN(fn.FreeCommandBuffers, uintptr(device), uintptr(pool), uintptr(len(buffers)), uintptr(unsafe.Pointer(&buffers[0])))
}

func BeginCommandBuffer(cmd CommandBuffer, info *CommandBufferBeginInfo) error {
	r, _, _ := purego.SyscallN(fn.BeginCommandBuffer, uintptr(cmd), uintptr(unsafe.Pointer(info)))
	return check(r)
}

func EndCommandBuffer(cmd CommandBuffer) error {
	r, _, _ := purego.SyscallN(fn.EndCommandBuffer, uintptr(cmd))
	return check(r)
}

func ResetCommandBuffer(cmd CommandBuffer) error {
	r, _, _ := purego.SyscallN(fn.ResetCommandBuffer, uintptr(cmd), 0)
	return check(r)
}

func CreateFence(device Device, signaled bool) (Fence, error) {
	info := FenceCreateInfo{SType: StructureTypeFenceCreateInfo}
	if signaled {
		info.Flags = FenceCreateSignaled
	}
	return create[Fence](fn.CreateFence, device, &info)
}

func DestroyFence(device Device, fence Fence) { destroy(fn.DestroyFence, device, fence) }

func WaitForFences(device Device, fences []Fence, timeout uint64) error {
	r, _, _ := purego.SyscallN(fn.WaitForFences, uintptr(device), uintptr(len(fences)), uintptr(unsafe.Pointer(&fences[0])), uintptr(True), uintptr(timeout))
	return check(r)
}

func ResetFences(device Device, fences []Fence) error {
	r, _, _ := purego.SyscallN(fn.ResetFences, uintptr(device), uintptr(len(fences)), uintptr(unsafe.Pointer(&fences[0])))
	return check(r)
}

func CreateSemaphore(device Device) (Semaphore, error) {
	return create[Semaphore](fn.CreateSemaphore, device, &SemaphoreCreateInfo{SType: StructureTypeSemaphoreCreateInfo})
}

func DestroySemaphore(device Device, semaphore Semaphore) {
	destroy(fn.DestroySemaphore, device, semaphore)
}

func CreateBuffer(device Device, info *BufferCreateInfo) (Buffer, error) {
	return create[Buffer](fn.CreateBuffer, device, info)
}

func DestroyBuffer(device Device, buffer Buffer) { destroy(fn.DestroyBuffer, device, buffer) }

func GetBufferMemoryRequirements(device Device, buffer Buffer) MemoryRequirements {
	var requirements MemoryRequirements
	purego.SyscallN(fn.GetBufferMemoryRequirements, uintptr(device), uintptr(buffer), uintptr(unsafe.Pointer(&requirements)))
	return requirements
}

func BindBufferMemory(device Device, buffer Buffer, memory DeviceMemory, offset uint64) error {
	r, _, _ := purego.SyscallN(fn.BindBufferMemory, uintptr(device), uintptr(buffer), uintptr(memory), uintptr(offset))
	return check(r)
}

func CreateImage(device Device, info *ImageCreateInfo) (Image, error) {
	return create[Image](fn.CreateImage, device, info)
}

func DestroyImage(device Device, image Image) { destroy(fn.DestroyImage, device, image) }

func GetImageMemoryRequirements(device Device, image Image) MemoryRequirements {
	var requirements MemoryRequirements
	purego.SyscallN(fn.GetImageMemoryRequirements, uintptr(device), uintptr(image), uintptr(unsafe.Pointer(&requirements)))
	return requirements
}

func BindImageMemory(device Device, image Image, memory DeviceMemory, offset uint64) error {
	r, _, _ := purego.SyscallN(fn.BindImageMemory, uintptr(device), uintptr(image), uintptr(memory), uintptr(offset))
	return check(r)
}

func AllocateMemory(device Device, info *MemoryAllocateInfo) (DeviceMemory, error) {
	return create[DeviceMemory](fn.AllocateMemory, device, info)
}

func FreeMemory(device Device, memory DeviceMemory) { destroy(fn.FreeMemory, device, memory) }

// MapMemory maps the whole allocation; the pointer is C memory, valid until UnmapMemory.
func MapMemory(device Device, memory DeviceMemory, offset, size uint64) (unsafe.Pointer, error) {
	var data unsafe.Pointer
	r, _, _ := purego.SyscallN(fn.MapMemory, uintptr(device), uintptr(memory), uintptr(offset), uintptr(size), 0, uintptr(unsafe.Pointer(&data)))
	return data, check(r)
}

func UnmapMemory(device Device, memory DeviceMemory) {
	purego.SyscallN(fn.UnmapMemory, uintptr(device), uintptr(memory))
}

func CreateImageView(device Device, info *ImageViewCreateInfo) (ImageView, error) {
	return create[ImageView](fn.CreateImageView, device, info)
}

func DestroyImageView(device Device, view ImageView) { destroy(fn.DestroyImageView, device, view) }

func CreateSampler(device Device, info *SamplerCreateInfo) (Sampler, error) {
	return create[Sampler](fn.CreateSampler, device, info)
}

func DestroySampler(device Device, sampler Sampler) { destroy(fn.DestroySampler, device, sampler) }

// CreateShaderModule takes SPIR-V bytes; they are copied into a uint32 slice for alignment.
func CreateShaderModule(device Device, spirv []byte) (ShaderModule, error) {
	if len(spirv) == 0 || len(spirv)%4 != 0 {
		return 0, fmt.Errorf("SPIR-V of %d bytes", len(spirv))
	}
	words := make([]uint32, len(spirv)/4)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), len(spirv)), spirv)
	info := ShaderModuleCreateInfo{SType: StructureTypeShaderModuleCreateInfo, CodeSize: uintptr(len(spirv)), PCode: &words[0]}
	return create[ShaderModule](fn.CreateShaderModule, device, &info)
}

func DestroyShaderModule(device Device, module ShaderModule) {
	destroy(fn.DestroyShaderModule, device, module)
}

func CreateDescriptorSetLayout(device Device, bindings []DescriptorSetLayoutBinding) (DescriptorSetLayout, error) {
	info := DescriptorSetLayoutCreateInfo{SType: StructureTypeDescriptorSetLayoutCreateInfo, BindingCount: uint32(len(bindings)), PBindings: &bindings[0]}
	return create[DescriptorSetLayout](fn.CreateDescriptorSetLayout, device, &info)
}

func DestroyDescriptorSetLayout(device Device, layout DescriptorSetLayout) {
	destroy(fn.DestroyDescriptorSetLayout, device, layout)
}

func CreateDescriptorPool(device Device, maxSets uint32, sizes []DescriptorPoolSize) (DescriptorPool, error) {
	info := DescriptorPoolCreateInfo{SType: StructureTypeDescriptorPoolCreateInfo, MaxSets: maxSets, PoolSizeCount: uint32(len(sizes)), PPoolSizes: &sizes[0]}
	return create[DescriptorPool](fn.CreateDescriptorPool, device, &info)
}

func DestroyDescriptorPool(device Device, pool DescriptorPool) {
	destroy(fn.DestroyDescriptorPool, device, pool)
}

func AllocateDescriptorSets(device Device, pool DescriptorPool, layouts []DescriptorSetLayout) ([]DescriptorSet, error) {
	info := DescriptorSetAllocateInfo{SType: StructureTypeDescriptorSetAllocateInfo, DescriptorPool: pool, DescriptorSetCount: uint32(len(layouts)), PSetLayouts: &layouts[0]}
	sets := make([]DescriptorSet, len(layouts))
	r, _, _ := purego.SyscallN(fn.AllocateDescriptorSets, uintptr(device), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&sets[0])))
	return sets, check(r)
}

func UpdateDescriptorSets(device Device, writes []WriteDescriptorSet) {
	if len(writes) == 0 {
		return
	}
	purego.SyscallN(fn.UpdateDescriptorSets, uintptr(device), uintptr(len(writes)), uintptr(unsafe.Pointer(&writes[0])), 0, 0)
}

func CreatePipelineLayout(device Device, layouts []DescriptorSetLayout, ranges []PushConstantRange) (PipelineLayout, error) {
	info := PipelineLayoutCreateInfo{SType: StructureTypePipelineLayoutCreateInfo, SetLayoutCount: uint32(len(layouts)), PushConstantRangeCount: uint32(len(ranges))}
	if len(layouts) > 0 {
		info.PSetLayouts = &layouts[0]
	}
	if len(ranges) > 0 {
		info.PPushConstantRanges = &ranges[0]
	}
	return create[PipelineLayout](fn.CreatePipelineLayout, device, &info)
}

func DestroyPipelineLayout(device Device, layout PipelineLayout) {
	destroy(fn.DestroyPipelineLayout, device, layout)
}

func CreateGraphicsPipeline(device Device, info *GraphicsPipelineCreateInfo) (Pipeline, error) {
	var pipeline Pipeline
	r, _, _ := purego.SyscallN(fn.CreateGraphicsPipelines, uintptr(device), 0, 1, uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&pipeline)))
	return pipeline, check(r)
}

func CreateComputePipeline(device Device, info *ComputePipelineCreateInfo) (Pipeline, error) {
	var pipeline Pipeline
	r, _, _ := purego.SyscallN(fn.CreateComputePipelines, uintptr(device), 0, 1, uintptr(unsafe.Pointer(info)), 0, uintptr(unsafe.Pointer(&pipeline)))
	return pipeline, check(r)
}

func DestroyPipeline(device Device, pipeline Pipeline) { destroy(fn.DestroyPipeline, device, pipeline) }

func CreateRenderPass(device Device, info *RenderPassCreateInfo) (RenderPass, error) {
	return create[RenderPass](fn.CreateRenderPass, device, info)
}

func DestroyRenderPass(device Device, pass RenderPass) { destroy(fn.DestroyRenderPass, device, pass) }

func CreateFramebuffer(device Device, info *FramebufferCreateInfo) (Framebuffer, error) {
	return create[Framebuffer](fn.CreateFramebuffer, device, info)
}

func DestroyFramebuffer(device Device, framebuffer Framebuffer) {
	destroy(fn.DestroyFramebuffer, device, framebuffer)
}

func CreateQueryPool(device Device, info *QueryPoolCreateInfo) (QueryPool, error) {
	return create[QueryPool](fn.CreateQueryPool, device, info)
}

func DestroyQueryPool(device Device, pool QueryPool) { destroy(fn.DestroyQueryPool, device, pool) }

// GetQueryPoolResults64 reads 64-bit results without waiting; NOT_READY leaves results unchanged.
func GetQueryPoolResults64(device Device, pool QueryPool, first uint32, results []uint64) int32 {
	r, _, _ := purego.SyscallN(fn.GetQueryPoolResults, uintptr(device), uintptr(pool), uintptr(first), uintptr(len(results)),
		uintptr(len(results)*8), uintptr(unsafe.Pointer(&results[0])), 8, QueryResult64)
	return int32(r)
}

func CmdResetQueryPool(cmd CommandBuffer, pool QueryPool, first, count uint32) {
	purego.SyscallN(fn.CmdResetQueryPool, uintptr(cmd), uintptr(pool), uintptr(first), uintptr(count))
}

func CmdWriteTimestamp(cmd CommandBuffer, stage uint32, pool QueryPool, query uint32) {
	purego.SyscallN(fn.CmdWriteTimestamp, uintptr(cmd), uintptr(stage), uintptr(pool), uintptr(query))
}

func CmdBeginRenderPass(cmd CommandBuffer, info *RenderPassBeginInfo) {
	purego.SyscallN(fn.CmdBeginRenderPass, uintptr(cmd), uintptr(unsafe.Pointer(info)), SubpassContentsInline)
}

func CmdEndRenderPass(cmd CommandBuffer) { purego.SyscallN(fn.CmdEndRenderPass, uintptr(cmd)) }

func CmdBindPipeline(cmd CommandBuffer, bindPoint uint32, pipeline Pipeline) {
	purego.SyscallN(fn.CmdBindPipeline, uintptr(cmd), uintptr(bindPoint), uintptr(pipeline))
}

func CmdBindDescriptorSets(cmd CommandBuffer, bindPoint uint32, layout PipelineLayout, first uint32, sets []DescriptorSet) {
	purego.SyscallN(fn.CmdBindDescriptorSets, uintptr(cmd), uintptr(bindPoint), uintptr(layout), uintptr(first), uintptr(len(sets)), uintptr(unsafe.Pointer(&sets[0])), 0, 0)
}

func CmdBindVertexBuffer(cmd CommandBuffer, buffer Buffer, offset uint64) {
	purego.SyscallN(fn.CmdBindVertexBuffers, uintptr(cmd), 0, 1, uintptr(unsafe.Pointer(&buffer)), uintptr(unsafe.Pointer(&offset)))
}

func CmdBindIndexBuffer(cmd CommandBuffer, buffer Buffer, offset uint64, indexType uint32) {
	purego.SyscallN(fn.CmdBindIndexBuffer, uintptr(cmd), uintptr(buffer), uintptr(offset), uintptr(indexType))
}

func CmdDraw(cmd CommandBuffer, vertexCount, instanceCount, firstVertex, firstInstance uint32) {
	purego.SyscallN(fn.CmdDraw, uintptr(cmd), uintptr(vertexCount), uintptr(instanceCount), uintptr(firstVertex), uintptr(firstInstance))
}

func CmdDrawIndexed(cmd CommandBuffer, indexCount, instanceCount, firstIndex uint32, vertexOffset int32, firstInstance uint32) {
	purego.SyscallN(fn.CmdDrawIndexed, uintptr(cmd), uintptr(indexCount), uintptr(instanceCount), uintptr(firstIndex), uintptr(uint32(vertexOffset)), uintptr(firstInstance))
}

func CmdDispatch(cmd CommandBuffer, x, y, z uint32) {
	purego.SyscallN(fn.CmdDispatch, uintptr(cmd), uintptr(x), uintptr(y), uintptr(z))
}

func CmdPipelineBarrier(cmd CommandBuffer, srcStage, dstStage, dependency uint32, buffers []BufferMemoryBarrier, images []ImageMemoryBarrier) {
	var bufferPointer, imagePointer unsafe.Pointer
	if len(buffers) > 0 {
		bufferPointer = unsafe.Pointer(&buffers[0])
	}
	if len(images) > 0 {
		imagePointer = unsafe.Pointer(&images[0])
	}
	purego.SyscallN(fn.CmdPipelineBarrier, uintptr(cmd), uintptr(srcStage), uintptr(dstStage), uintptr(dependency), 0, 0,
		uintptr(len(buffers)), uintptr(bufferPointer), uintptr(len(images)), uintptr(imagePointer))
}

func CmdCopyBuffer(cmd CommandBuffer, src, dst Buffer, regions []BufferCopy) {
	purego.SyscallN(fn.CmdCopyBuffer, uintptr(cmd), uintptr(src), uintptr(dst), uintptr(len(regions)), uintptr(unsafe.Pointer(&regions[0])))
}

func CmdCopyBufferToImage(cmd CommandBuffer, src Buffer, dst Image, layout uint32, regions []BufferImageCopy) {
	purego.SyscallN(fn.CmdCopyBufferToImage, uintptr(cmd), uintptr(src), uintptr(dst), uintptr(layout), uintptr(len(regions)), uintptr(unsafe.Pointer(&regions[0])))
}

func CmdCopyImageToBuffer(cmd CommandBuffer, src Image, layout uint32, dst Buffer, regions []BufferImageCopy) {
	purego.SyscallN(fn.CmdCopyImageToBuffer, uintptr(cmd), uintptr(src), uintptr(layout), uintptr(dst), uintptr(len(regions)), uintptr(unsafe.Pointer(&regions[0])))
}

func CmdSetViewport(cmd CommandBuffer, viewport Viewport) {
	purego.SyscallN(fn.CmdSetViewport, uintptr(cmd), 0, 1, uintptr(unsafe.Pointer(&viewport)))
}

func CmdSetScissor(cmd CommandBuffer, scissor Rect2D) {
	purego.SyscallN(fn.CmdSetScissor, uintptr(cmd), 0, 1, uintptr(unsafe.Pointer(&scissor)))
}

func CmdPushConstants(cmd CommandBuffer, layout PipelineLayout, stages, offset uint32, data unsafe.Pointer, size uint32) {
	purego.SyscallN(fn.CmdPushConstants, uintptr(cmd), uintptr(layout), uintptr(stages), uintptr(offset), uintptr(size), uintptr(data))
}

func CmdFillBuffer(cmd CommandBuffer, dst Buffer, offset, size uint64, data uint32) {
	purego.SyscallN(fn.CmdFillBuffer, uintptr(cmd), uintptr(dst), uintptr(offset), uintptr(size), uintptr(data))
}
