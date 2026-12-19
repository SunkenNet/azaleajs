//go:build render

package vk

const (
	StructureTypeApplicationInfo                     = 0
	StructureTypeInstanceCreateInfo                  = 1
	StructureTypeDeviceQueueCreateInfo               = 2
	StructureTypeDeviceCreateInfo                    = 3
	StructureTypeSubmitInfo                          = 4
	StructureTypeMemoryAllocateInfo                  = 5
	StructureTypeFenceCreateInfo                     = 8
	StructureTypeSemaphoreCreateInfo                 = 9
	StructureTypeQueryPoolCreateInfo                 = 11
	StructureTypeBufferCreateInfo                    = 12
	StructureTypeImageCreateInfo                     = 14
	StructureTypeImageViewCreateInfo                 = 15
	StructureTypeShaderModuleCreateInfo              = 16
	StructureTypePipelineShaderStageCreateInfo       = 18
	StructureTypePipelineVertexInputStateCreateInfo  = 19
	StructureTypePipelineInputAssemblyStateCreate    = 20
	StructureTypePipelineViewportStateCreateInfo     = 22
	StructureTypePipelineRasterizationStateCreate    = 23
	StructureTypePipelineMultisampleStateCreateInfo  = 24
	StructureTypePipelineDepthStencilStateCreateInfo = 25
	StructureTypePipelineColorBlendStateCreateInfo   = 26
	StructureTypePipelineDynamicStateCreateInfo      = 27
	StructureTypeGraphicsPipelineCreateInfo          = 28
	StructureTypeComputePipelineCreateInfo           = 29
	StructureTypePipelineLayoutCreateInfo            = 30
	StructureTypeSamplerCreateInfo                   = 31
	StructureTypeDescriptorSetLayoutCreateInfo       = 32
	StructureTypeDescriptorPoolCreateInfo            = 33
	StructureTypeDescriptorSetAllocateInfo           = 34
	StructureTypeWriteDescriptorSet                  = 35
	StructureTypeFramebufferCreateInfo               = 37
	StructureTypeRenderPassCreateInfo                = 38
	StructureTypeCommandPoolCreateInfo               = 39
	StructureTypeCommandBufferAllocateInfo           = 40
	StructureTypeCommandBufferBeginInfo              = 42
	StructureTypeRenderPassBeginInfo                 = 43
	StructureTypeBufferMemoryBarrier                 = 44
	StructureTypeImageMemoryBarrier                  = 45
	StructureTypeSwapchainCreateInfoKHR              = 1000001000
	StructureTypePresentInfoKHR                      = 1000001001
)

const (
	Success           = 0
	SuboptimalKHR     = 1000001003
	ErrorOutOfDateKHR = -1000001004
)

const (
	FormatR8G8B8A8Unorm   Format = 37
	FormatR8G8B8A8Srgb    Format = 43
	FormatB8G8R8A8Unorm   Format = 44
	FormatB8G8R8A8Srgb    Format = 50
	FormatR32Uint         Format = 98
	FormatR32Sfloat       Format = 100
	FormatR32G32Sfloat    Format = 103
	FormatR32G32B32Sfloat Format = 106
	FormatD32Sfloat       Format = 126
)

const (
	PresentModeMailboxKHR = 1
	PresentModeFifoKHR    = 2
)

const (
	ImageLayoutUndefined                     = 0
	ImageLayoutGeneral                       = 1
	ImageLayoutColorAttachmentOptimal        = 2
	ImageLayoutDepthStencilAttachmentOptimal = 3
	ImageLayoutShaderReadOnlyOptimal         = 5
	ImageLayoutTransferSrcOptimal            = 6
	ImageLayoutTransferDstOptimal            = 7
	ImageLayoutPresentSrcKHR                 = 1000001002
)

const (
	PipelineStageTopOfPipe             = 0x1
	PipelineStageVertexInput           = 0x4
	PipelineStageVertexShader          = 0x8
	PipelineStageFragmentShader        = 0x80
	PipelineStageEarlyFragmentTests    = 0x100
	PipelineStageLateFragmentTests     = 0x200
	PipelineStageColorAttachmentOutput = 0x400
	PipelineStageComputeShader         = 0x800
	PipelineStageTransfer              = 0x1000
	PipelineStageBottomOfPipe          = 0x2000
)

const (
	AccessIndexRead                   = 0x2
	AccessVertexAttributeRead         = 0x4
	AccessShaderRead                  = 0x20
	AccessShaderWrite                 = 0x40
	AccessColorAttachmentRead         = 0x80
	AccessColorAttachmentWrite        = 0x100
	AccessDepthStencilAttachmentWrite = 0x400
	AccessTransferRead                = 0x800
	AccessTransferWrite               = 0x1000
)

const (
	BufferUsageTransferSrc   = 0x1
	BufferUsageTransferDst   = 0x2
	BufferUsageUniformBuffer = 0x10
	BufferUsageStorageBuffer = 0x20
	BufferUsageIndexBuffer   = 0x40
	BufferUsageVertexBuffer  = 0x80
)

const (
	ImageUsageTransferSrc            = 0x1
	ImageUsageTransferDst            = 0x2
	ImageUsageSampled                = 0x4
	ImageUsageStorage                = 0x8
	ImageUsageColorAttachment        = 0x10
	ImageUsageDepthStencilAttachment = 0x20
)

const (
	MemoryPropertyDeviceLocal  = 0x1
	MemoryPropertyHostVisible  = 0x2
	MemoryPropertyHostCoherent = 0x4
)

const (
	QueueGraphics = 0x1
	QueueCompute  = 0x2
)

const (
	DescriptorTypeCombinedImageSampler = 1
	DescriptorTypeSampledImage         = 2
	DescriptorTypeStorageImage         = 3
	DescriptorTypeUniformBuffer        = 6
	DescriptorTypeStorageBuffer        = 7
)

const (
	ShaderStageVertex   = 0x1
	ShaderStageFragment = 0x10
	ShaderStageCompute  = 0x20
)

const (
	ImageType2D               = 1
	ImageViewType2D           = 1
	ImageTilingOptimal        = 0
	SampleCount1              = 1
	SharingModeExclusive      = 0
	ImageAspectColor          = 0x1
	ImageAspectDepth          = 0x2
	FilterNearest             = 0
	SamplerMipmapModeNearest  = 0
	SamplerAddressClampToEdge = 2
)

const (
	CompareOpGreaterOrEqual = 6
	CompareOpAlways         = 7
)

const (
	TopologyLineList     = 1
	TopologyTriangleList = 3
	PolygonModeFill      = 0
	PolygonModeLine      = 1
	CullModeNone         = 0
	CullModeBack         = 2
	FrontFaceCCW         = 0
)

const (
	BlendFactorZero             = 0
	BlendFactorOne              = 1
	BlendFactorSrcAlpha         = 6
	BlendFactorOneMinusSrcAlpha = 7
	BlendFactorOneMinusDstAlpha = 9
	BlendOpAdd                  = 0
	ColorComponentRGBA          = 0xf
	DynamicStateViewport        = 0
	DynamicStateScissor         = 1
)

const (
	AttachmentLoadOpLoad      = 0
	AttachmentLoadOpClear     = 1
	AttachmentLoadOpDontCare  = 2
	AttachmentStoreOpStore    = 0
	AttachmentStoreOpDontCare = 1
	PipelineBindPointGraphics = 0
	PipelineBindPointCompute  = 1
	VertexInputRateVertex     = 0
	IndexTypeUint32           = 1
	CommandBufferLevelPrimary = 0
	DependencyByRegion        = 0x1
	SubpassContentsInline     = 0
)

const (
	CommandPoolCreateResetCommandBuffer = 0x2
	CommandBufferUsageOneTimeSubmit     = 0x1
	FenceCreateSignaled                 = 0x1
	CompositeAlphaOpaqueKHR             = 0x1
	QueryTypeTimestamp                  = 2
	QueryResult64                       = 0x1
)

const (
	SubpassExternal    = ^uint32(0)
	QueueFamilyIgnored = ^uint32(0)
	WholeSize          = ^uint64(0)
)

func MakeAPIVersion(variant, major, minor, patch uint32) uint32 {
	return variant<<29 | major<<22 | minor<<12 | patch
}
