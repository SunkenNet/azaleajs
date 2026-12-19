//go:build render

package render

import (
	"fmt"

	"azaleajs/internal/render/vk"
)

var mainName = vk.CString("main")

type graphicsSpec struct {
	vert, frag   []byte // SPIR-V
	layout       vk.PipelineLayout
	pass         vk.RenderPass
	stride       uint32
	attributes   []vk.VertexInputAttributeDescription
	topology     uint32
	polygon      uint32
	cull         uint32
	depthTest    bool
	depthWrite   bool
	blend        *vk.PipelineColorBlendAttachmentState
	depthCompare uint32
}

func createGraphicsPipeline(g *gpu, spec graphicsSpec) vk.Pipeline {
	vert, frag := g.shader(spec.vert), g.shader(spec.frag)
	defer vk.DestroyShaderModule(g.device, vert)
	defer vk.DestroyShaderModule(g.device, frag)
	stages := []vk.PipelineShaderStageCreateInfo{
		{SType: vk.StructureTypePipelineShaderStageCreateInfo, Stage: vk.ShaderStageVertex, Module: vert, PName: mainName},
		{SType: vk.StructureTypePipelineShaderStageCreateInfo, Stage: vk.ShaderStageFragment, Module: frag, PName: mainName},
	}
	vertexInput := &vk.PipelineVertexInputStateCreateInfo{SType: vk.StructureTypePipelineVertexInputStateCreateInfo}
	if len(spec.attributes) > 0 {
		binding := &vk.VertexInputBindingDescription{Stride: spec.stride, InputRate: vk.VertexInputRateVertex}
		vertexInput.VertexBindingDescriptionCount = 1
		vertexInput.PVertexBindingDescriptions = binding
		vertexInput.VertexAttributeDescriptionCount = uint32(len(spec.attributes))
		vertexInput.PVertexAttributeDescriptions = &spec.attributes[0]
	}
	blend := vk.PipelineColorBlendAttachmentState{ColorWriteMask: vk.ColorComponentRGBA}
	if spec.blend != nil {
		blend = *spec.blend
	}
	dynamic := []uint32{vk.DynamicStateViewport, vk.DynamicStateScissor}
	compare := spec.depthCompare
	if compare == 0 {
		compare = vk.CompareOpGreaterOrEqual
	}
	info := &vk.GraphicsPipelineCreateInfo{
		SType:             vk.StructureTypeGraphicsPipelineCreateInfo,
		StageCount:        uint32(len(stages)),
		PStages:           &stages[0],
		PVertexInputState: vertexInput,
		PInputAssemblyState: &vk.PipelineInputAssemblyStateCreateInfo{
			SType: vk.StructureTypePipelineInputAssemblyStateCreate, Topology: spec.topology,
		},
		PViewportState: &vk.PipelineViewportStateCreateInfo{
			SType: vk.StructureTypePipelineViewportStateCreateInfo, ViewportCount: 1, ScissorCount: 1,
		},
		PRasterizationState: &vk.PipelineRasterizationStateCreateInfo{
			SType:       vk.StructureTypePipelineRasterizationStateCreate,
			PolygonMode: spec.polygon,
			CullMode:    spec.cull,
			FrontFace:   vk.FrontFaceCCW,
			LineWidth:   1,
		},
		PMultisampleState: &vk.PipelineMultisampleStateCreateInfo{
			SType: vk.StructureTypePipelineMultisampleStateCreateInfo, RasterizationSamples: vk.SampleCount1, MinSampleShading: 1,
		},
		PDepthStencilState: &vk.PipelineDepthStencilStateCreateInfo{
			SType:            vk.StructureTypePipelineDepthStencilStateCreateInfo,
			DepthTestEnable:  boolVk(spec.depthTest),
			DepthWriteEnable: boolVk(spec.depthWrite),
			DepthCompareOp:   compare,
			MaxDepthBounds:   1,
		},
		PColorBlendState: &vk.PipelineColorBlendStateCreateInfo{
			SType: vk.StructureTypePipelineColorBlendStateCreateInfo, AttachmentCount: 1, PAttachments: &blend,
		},
		PDynamicState: &vk.PipelineDynamicStateCreateInfo{
			SType: vk.StructureTypePipelineDynamicStateCreateInfo, DynamicStateCount: uint32(len(dynamic)), PDynamicStates: &dynamic[0],
		},
		Layout:            spec.layout,
		RenderPass:        spec.pass,
		BasePipelineIndex: -1,
	}
	pipeline, err := vk.CreateGraphicsPipeline(g.device, info)
	if err != nil {
		panic(fmt.Sprintf("creating a graphics pipeline: %v", err))
	}
	return pipeline
}

func createComputePipeline(g *gpu, spirv []byte, layout vk.PipelineLayout) vk.Pipeline {
	module := g.shader(spirv)
	defer vk.DestroyShaderModule(g.device, module)
	pipeline, err := vk.CreateComputePipeline(g.device, &vk.ComputePipelineCreateInfo{
		SType: vk.StructureTypeComputePipelineCreateInfo,
		Stage: vk.PipelineShaderStageCreateInfo{
			SType: vk.StructureTypePipelineShaderStageCreateInfo, Stage: vk.ShaderStageCompute, Module: module, PName: mainName,
		},
		Layout:            layout,
		BasePipelineIndex: -1,
	})
	if err != nil {
		panic(fmt.Sprintf("creating a compute pipeline: %v", err))
	}
	return pipeline
}

func boolVk(b bool) vk.Bool32 {
	if b {
		return vk.True
	}
	return vk.False
}

func setLayout(g *gpu, bindings ...vk.DescriptorSetLayoutBinding) vk.DescriptorSetLayout {
	layout, err := vk.CreateDescriptorSetLayout(g.device, bindings)
	if err != nil {
		panic(fmt.Sprintf("creating a descriptor set layout: %v", err))
	}
	return layout
}

func binding(index, kind, stages uint32) vk.DescriptorSetLayoutBinding {
	return vk.DescriptorSetLayoutBinding{Binding: index, DescriptorType: kind, DescriptorCount: 1, StageFlags: stages}
}

func pipelineLayout(g *gpu, layouts []vk.DescriptorSetLayout, ranges []vk.PushConstantRange) vk.PipelineLayout {
	layout, err := vk.CreatePipelineLayout(g.device, layouts, ranges)
	if err != nil {
		panic(fmt.Sprintf("creating a pipeline layout: %v", err))
	}
	return layout
}

func descriptorPool(g *gpu, maxSets uint32, sizes ...vk.DescriptorPoolSize) vk.DescriptorPool {
	pool, err := vk.CreateDescriptorPool(g.device, maxSets, sizes)
	if err != nil {
		panic(fmt.Sprintf("creating a descriptor pool: %v", err))
	}
	return pool
}

func allocateSets(g *gpu, pool vk.DescriptorPool, layout vk.DescriptorSetLayout, n int) []vk.DescriptorSet {
	layouts := make([]vk.DescriptorSetLayout, n)
	for i := range layouts {
		layouts[i] = layout
	}
	sets, err := vk.AllocateDescriptorSets(g.device, pool, layouts)
	if err != nil {
		panic(fmt.Sprintf("allocating descriptor sets: %v", err))
	}
	return sets
}

// descriptorSets makes a layout of the bindings and n sets of it, allocated from their own pool.
func descriptorSets(g *gpu, n uint32, bindings ...vk.DescriptorSetLayoutBinding) (vk.DescriptorSetLayout, vk.DescriptorPool, []vk.DescriptorSet) {
	sizes := make([]vk.DescriptorPoolSize, len(bindings))
	for i, b := range bindings {
		sizes[i] = vk.DescriptorPoolSize{Type: b.DescriptorType, DescriptorCount: b.DescriptorCount * n}
	}
	layout, pool := setLayout(g, bindings...), descriptorPool(g, n, sizes...)
	return layout, pool, allocateSets(g, pool, layout, int(n))
}

func writeBuffer(set vk.DescriptorSet, index, kind uint32, b *buffer) vk.WriteDescriptorSet {
	return vk.WriteDescriptorSet{
		SType: vk.StructureTypeWriteDescriptorSet, DstSet: set, DstBinding: index, DescriptorCount: 1, DescriptorType: kind,
		PBufferInfo: &vk.DescriptorBufferInfo{Buffer: b.handle, Range: vk.WholeSize},
	}
}

func writeImage(set vk.DescriptorSet, index, kind uint32, sampler vk.Sampler, view vk.ImageView, layout uint32) vk.WriteDescriptorSet {
	return vk.WriteDescriptorSet{
		SType: vk.StructureTypeWriteDescriptorSet, DstSet: set, DstBinding: index, DescriptorCount: 1, DescriptorType: kind,
		PImageInfo: &vk.DescriptorImageInfo{Sampler: sampler, ImageView: view, ImageLayout: layout},
	}
}

func blockVertexAttributes() []vk.VertexInputAttributeDescription {
	return []vk.VertexInputAttributeDescription{
		{Location: 0, Format: vk.FormatR32G32B32Sfloat, Offset: 0},
		{Location: 1, Format: vk.FormatR32Sfloat, Offset: 12},
		{Location: 2, Format: vk.FormatR32G32Sfloat, Offset: 16},
		{Location: 3, Format: vk.FormatR32G32B32Sfloat, Offset: 24},
	}
}
