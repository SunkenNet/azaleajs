//go:build render

package vk

import (
	"testing"
	"unsafe"
)

// The sizes and offsets are what gcc reports for Vulkan-Headers v1.4.341 on x86_64 Linux.
func TestStructLayoutsMatchC(t *testing.T) {
	cases := []struct {
		name      string
		got, want uintptr
	}{
		{"VkApplicationInfo", unsafe.Sizeof(ApplicationInfo{}), 48},
		{"VkInstanceCreateInfo", unsafe.Sizeof(InstanceCreateInfo{}), 64},
		{"VkExtensionProperties", unsafe.Sizeof(ExtensionProperties{}), 260},
		{"VkLayerProperties", unsafe.Sizeof(LayerProperties{}), 520},
		{"VkQueueFamilyProperties", unsafe.Sizeof(QueueFamilyProperties{}), 24},
		{"VkPhysicalDeviceMemoryProperties", unsafe.Sizeof(PhysicalDeviceMemoryProperties{}), 520},
		{"VkPhysicalDeviceMemoryProperties.memoryHeaps", unsafe.Offsetof(PhysicalDeviceMemoryProperties{}.MemoryHeaps), 264},
		{"VkPhysicalDeviceFeatures", unsafe.Sizeof(PhysicalDeviceFeatures{}), 220},
		{"VkPhysicalDeviceProperties", unsafe.Sizeof(PhysicalDeviceProperties{}), 824},
		{"VkDeviceQueueCreateInfo", unsafe.Sizeof(DeviceQueueCreateInfo{}), 40},
		{"VkDeviceCreateInfo", unsafe.Sizeof(DeviceCreateInfo{}), 72},
		{"VkSurfaceCapabilitiesKHR", unsafe.Sizeof(SurfaceCapabilitiesKHR{}), 52},
		{"VkSwapchainCreateInfoKHR", unsafe.Sizeof(SwapchainCreateInfoKHR{}), 104},
		{"VkSwapchainCreateInfoKHR.oldSwapchain", unsafe.Offsetof(SwapchainCreateInfoKHR{}.OldSwapchain), 96},
		{"VkPresentInfoKHR", unsafe.Sizeof(PresentInfoKHR{}), 64},
		{"VkCommandPoolCreateInfo", unsafe.Sizeof(CommandPoolCreateInfo{}), 24},
		{"VkCommandBufferAllocateInfo", unsafe.Sizeof(CommandBufferAllocateInfo{}), 32},
		{"VkCommandBufferBeginInfo", unsafe.Sizeof(CommandBufferBeginInfo{}), 32},
		{"VkSubmitInfo", unsafe.Sizeof(SubmitInfo{}), 72},
		{"VkBufferCreateInfo", unsafe.Sizeof(BufferCreateInfo{}), 56},
		{"VkMemoryRequirements", unsafe.Sizeof(MemoryRequirements{}), 24},
		{"VkMemoryAllocateInfo", unsafe.Sizeof(MemoryAllocateInfo{}), 32},
		{"VkImageCreateInfo", unsafe.Sizeof(ImageCreateInfo{}), 88},
		{"VkImageCreateInfo.initialLayout", unsafe.Offsetof(ImageCreateInfo{}.InitialLayout), 80},
		{"VkImageViewCreateInfo", unsafe.Sizeof(ImageViewCreateInfo{}), 80},
		{"VkSamplerCreateInfo", unsafe.Sizeof(SamplerCreateInfo{}), 80},
		{"VkShaderModuleCreateInfo", unsafe.Sizeof(ShaderModuleCreateInfo{}), 40},
		{"VkDescriptorSetLayoutBinding", unsafe.Sizeof(DescriptorSetLayoutBinding{}), 24},
		{"VkDescriptorSetLayoutCreateInfo", unsafe.Sizeof(DescriptorSetLayoutCreateInfo{}), 32},
		{"VkDescriptorPoolCreateInfo", unsafe.Sizeof(DescriptorPoolCreateInfo{}), 40},
		{"VkDescriptorSetAllocateInfo", unsafe.Sizeof(DescriptorSetAllocateInfo{}), 40},
		{"VkDescriptorImageInfo", unsafe.Sizeof(DescriptorImageInfo{}), 24},
		{"VkDescriptorBufferInfo", unsafe.Sizeof(DescriptorBufferInfo{}), 24},
		{"VkWriteDescriptorSet", unsafe.Sizeof(WriteDescriptorSet{}), 64},
		{"VkPipelineLayoutCreateInfo", unsafe.Sizeof(PipelineLayoutCreateInfo{}), 48},
		{"VkPipelineShaderStageCreateInfo", unsafe.Sizeof(PipelineShaderStageCreateInfo{}), 48},
		{"VkPipelineVertexInputStateCreateInfo", unsafe.Sizeof(PipelineVertexInputStateCreateInfo{}), 48},
		{"VkPipelineInputAssemblyStateCreateInfo", unsafe.Sizeof(PipelineInputAssemblyStateCreateInfo{}), 32},
		{"VkPipelineViewportStateCreateInfo", unsafe.Sizeof(PipelineViewportStateCreateInfo{}), 48},
		{"VkPipelineRasterizationStateCreateInfo", unsafe.Sizeof(PipelineRasterizationStateCreateInfo{}), 64},
		{"VkPipelineMultisampleStateCreateInfo", unsafe.Sizeof(PipelineMultisampleStateCreateInfo{}), 48},
		{"VkPipelineDepthStencilStateCreateInfo", unsafe.Sizeof(PipelineDepthStencilStateCreateInfo{}), 104},
		{"VkPipelineColorBlendAttachmentState", unsafe.Sizeof(PipelineColorBlendAttachmentState{}), 32},
		{"VkPipelineColorBlendStateCreateInfo", unsafe.Sizeof(PipelineColorBlendStateCreateInfo{}), 56},
		{"VkPipelineDynamicStateCreateInfo", unsafe.Sizeof(PipelineDynamicStateCreateInfo{}), 32},
		{"VkGraphicsPipelineCreateInfo", unsafe.Sizeof(GraphicsPipelineCreateInfo{}), 144},
		{"VkGraphicsPipelineCreateInfo.layout", unsafe.Offsetof(GraphicsPipelineCreateInfo{}.Layout), 104},
		{"VkGraphicsPipelineCreateInfo.basePipelineIndex", unsafe.Offsetof(GraphicsPipelineCreateInfo{}.BasePipelineIndex), 136},
		{"VkComputePipelineCreateInfo", unsafe.Sizeof(ComputePipelineCreateInfo{}), 96},
		{"VkComputePipelineCreateInfo.stage", unsafe.Offsetof(ComputePipelineCreateInfo{}.Stage), 24},
		{"VkComputePipelineCreateInfo.layout", unsafe.Offsetof(ComputePipelineCreateInfo{}.Layout), 72},
		{"VkAttachmentDescription", unsafe.Sizeof(AttachmentDescription{}), 36},
		{"VkSubpassDescription", unsafe.Sizeof(SubpassDescription{}), 72},
		{"VkSubpassDependency", unsafe.Sizeof(SubpassDependency{}), 28},
		{"VkRenderPassCreateInfo", unsafe.Sizeof(RenderPassCreateInfo{}), 64},
		{"VkFramebufferCreateInfo", unsafe.Sizeof(FramebufferCreateInfo{}), 64},
		{"VkRenderPassBeginInfo", unsafe.Sizeof(RenderPassBeginInfo{}), 64},
		{"VkRenderPassBeginInfo.pClearValues", unsafe.Offsetof(RenderPassBeginInfo{}.PClearValues), 56},
		{"VkBufferMemoryBarrier", unsafe.Sizeof(BufferMemoryBarrier{}), 56},
		{"VkImageMemoryBarrier", unsafe.Sizeof(ImageMemoryBarrier{}), 72},
		{"VkImageMemoryBarrier.subresourceRange", unsafe.Offsetof(ImageMemoryBarrier{}.SubresourceRange), 48},
		{"VkBufferImageCopy", unsafe.Sizeof(BufferImageCopy{}), 56},
		{"VkQueryPoolCreateInfo", unsafe.Sizeof(QueryPoolCreateInfo{}), 32},
		{"VkClearValue", unsafe.Sizeof(ClearValue{}), 16},
		{"VkViewport", unsafe.Sizeof(Viewport{}), 24},
		{"VkRect2D", unsafe.Sizeof(Rect2D{}), 16},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %d, C has %d", c.name, c.got, c.want)
		}
	}
	if FeatureFillModeNonSolid != 13 || FeatureShaderSampledImageArrayDynamicIndex != 34 {
		t.Error("feature indexes")
	}
}
