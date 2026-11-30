//! Reading the presented swapchain image back to the CPU for `--screenshot`.

use ash::vk;
use vk_mem::{Alloc, Allocation, AllocationCreateFlags, AllocationCreateInfo, MemoryUsage};

use crate::renderer::vulkan::context::VkContext;

/// A host-visible buffer the swapchain image is copied into.
pub struct Readback {
    buffer: vk::Buffer,
    allocation: Allocation,
    width: u32,
    height: u32,
    format: vk::Format,
}

impl Readback {
    pub fn new(ctx: &VkContext, width: u32, height: u32, format: vk::Format) -> Self {
        let size = width as vk::DeviceSize * height as vk::DeviceSize * 4;
        let info = vk::BufferCreateInfo::default()
            .size(size)
            .usage(vk::BufferUsageFlags::TRANSFER_DST)
            .sharing_mode(vk::SharingMode::EXCLUSIVE);
        let alloc = AllocationCreateInfo {
            usage: MemoryUsage::AutoPreferHost,
            flags: AllocationCreateFlags::MAPPED | AllocationCreateFlags::HOST_ACCESS_RANDOM,
            ..Default::default()
        };
        let (buffer, allocation) = unsafe {
            ctx.allocator()
                .create_buffer(&info, &alloc)
                .expect("creating the screenshot buffer")
        };
        Self {
            buffer,
            allocation,
            width,
            height,
            format,
        }
    }

    /// Record copying `image` (in `PRESENT_SRC_KHR`, after the UI pass) into
    /// this buffer, leaving the image in `PRESENT_SRC_KHR` again.
    pub fn record_copy(&self, ctx: &VkContext, cmd: vk::CommandBuffer, image: vk::Image) {
        let device = ctx.device();
        let range = vk::ImageSubresourceRange::default()
            .aspect_mask(vk::ImageAspectFlags::COLOR)
            .level_count(1)
            .layer_count(1);
        let to_src = vk::ImageMemoryBarrier::default()
            .src_access_mask(vk::AccessFlags::COLOR_ATTACHMENT_WRITE)
            .dst_access_mask(vk::AccessFlags::TRANSFER_READ)
            .old_layout(vk::ImageLayout::PRESENT_SRC_KHR)
            .new_layout(vk::ImageLayout::TRANSFER_SRC_OPTIMAL)
            .src_queue_family_index(vk::QUEUE_FAMILY_IGNORED)
            .dst_queue_family_index(vk::QUEUE_FAMILY_IGNORED)
            .image(image)
            .subresource_range(range);
        let to_present = vk::ImageMemoryBarrier::default()
            .src_access_mask(vk::AccessFlags::TRANSFER_READ)
            .dst_access_mask(vk::AccessFlags::empty())
            .old_layout(vk::ImageLayout::TRANSFER_SRC_OPTIMAL)
            .new_layout(vk::ImageLayout::PRESENT_SRC_KHR)
            .src_queue_family_index(vk::QUEUE_FAMILY_IGNORED)
            .dst_queue_family_index(vk::QUEUE_FAMILY_IGNORED)
            .image(image)
            .subresource_range(range);
        let to_host = vk::BufferMemoryBarrier::default()
            .src_access_mask(vk::AccessFlags::TRANSFER_WRITE)
            .dst_access_mask(vk::AccessFlags::HOST_READ)
            .src_queue_family_index(vk::QUEUE_FAMILY_IGNORED)
            .dst_queue_family_index(vk::QUEUE_FAMILY_IGNORED)
            .buffer(self.buffer)
            .size(vk::WHOLE_SIZE);
        let region = vk::BufferImageCopy::default()
            .image_subresource(
                vk::ImageSubresourceLayers::default()
                    .aspect_mask(vk::ImageAspectFlags::COLOR)
                    .layer_count(1),
            )
            .image_extent(vk::Extent3D {
                width: self.width,
                height: self.height,
                depth: 1,
            });
        unsafe {
            device.cmd_pipeline_barrier(
                cmd,
                vk::PipelineStageFlags::COLOR_ATTACHMENT_OUTPUT,
                vk::PipelineStageFlags::TRANSFER,
                vk::DependencyFlags::empty(),
                &[],
                &[],
                &[to_src],
            );
            device.cmd_copy_image_to_buffer(
                cmd,
                image,
                vk::ImageLayout::TRANSFER_SRC_OPTIMAL,
                self.buffer,
                &[region],
            );
            device.cmd_pipeline_barrier(
                cmd,
                vk::PipelineStageFlags::TRANSFER,
                vk::PipelineStageFlags::BOTTOM_OF_PIPE | vk::PipelineStageFlags::HOST,
                vk::DependencyFlags::empty(),
                &[],
                &[to_host],
                &[to_present],
            );
        }
    }

    /// Read the pixels (call after the copy's fence signalled) and free the
    /// buffer.
    pub fn finish(mut self, ctx: &VkContext) -> image::RgbaImage {
        let len = self.width as usize * self.height as usize * 4;
        let allocator = ctx.allocator();
        let mut pixels = vec![0u8; len];
        unsafe {
            let _ = allocator.invalidate_allocation(&self.allocation, 0, vk::WHOLE_SIZE);
            let ptr = allocator
                .map_memory(&mut self.allocation)
                .expect("mapping the screenshot buffer");
            std::ptr::copy_nonoverlapping(ptr, pixels.as_mut_ptr(), len);
            allocator.unmap_memory(&mut self.allocation);
            allocator.destroy_buffer(self.buffer, &mut self.allocation);
        }
        let bgra = matches!(
            self.format,
            vk::Format::B8G8R8A8_SRGB | vk::Format::B8G8R8A8_UNORM
        );
        for px in pixels.as_chunks_mut::<4>().0 {
            if bgra {
                px.swap(0, 2);
            }
            px[3] = 255;
        }
        image::RgbaImage::from_raw(self.width, self.height, pixels)
            .expect("screenshot buffer has the image's size")
    }
}
