//go:build render

package render

import (
	"fmt"
	"sync"
	"unsafe"

	"azaleajs/internal/render/vk"
)

// Memory comes in 64 MiB pages shared by many resources, because drivers cap the number of allocations (often at
// 4096) and a world has more section meshes than that.
const pageSize = 64 << 20

type allocation struct {
	memory vk.DeviceMemory
	offset uint64
	size   uint64
	mapped unsafe.Pointer
	page   *memoryPage
}

type span struct{ offset, size uint64 }

type memoryPage struct {
	memory    vk.DeviceMemory
	size      uint64
	mapped    unsafe.Pointer
	free      []span
	used      int
	dedicated bool
	key       poolKey
}

// poolKey keeps buffers and optimal images in separate pages, so bufferImageGranularity never matters.
type poolKey struct {
	typeIndex uint32
	image     bool
}

type allocator struct {
	mu       sync.Mutex
	device   vk.Device
	memProps *vk.PhysicalDeviceMemoryProperties
	pages    map[poolKey][]*memoryPage
}

func newAllocator(device vk.Device, memProps *vk.PhysicalDeviceMemoryProperties) *allocator {
	return &allocator{device: device, memProps: memProps, pages: map[poolKey][]*memoryPage{}}
}

func (a *allocator) memoryType(bits, want uint32) (uint32, bool) {
	for i := range a.memProps.MemoryTypeCount {
		if bits&(1<<i) != 0 && a.memProps.MemoryTypes[i].PropertyFlags&want == want {
			return i, true
		}
	}
	return 0, false
}

func (a *allocator) allocate(req vk.MemoryRequirements, want uint32, image bool) (allocation, error) {
	typeIndex, ok := a.memoryType(req.MemoryTypeBits, want)
	if !ok && want == vk.MemoryPropertyDeviceLocal {
		typeIndex, ok = a.memoryType(req.MemoryTypeBits, 0)
	}
	if !ok {
		return allocation{}, fmt.Errorf("no memory type with flags %#x for bits %#x", want, req.MemoryTypeBits)
	}
	host := a.memProps.MemoryTypes[typeIndex].PropertyFlags&vk.MemoryPropertyHostVisible != 0
	key := poolKey{typeIndex: typeIndex, image: image}
	align := max(req.Alignment, 1)

	a.mu.Lock()
	defer a.mu.Unlock()
	if req.Size > pageSize/2 {
		page, err := a.newPage(key, req.Size, host, true)
		if err != nil {
			return allocation{}, err
		}
		page.free = nil
		page.used = 1
		return allocation{memory: page.memory, size: req.Size, mapped: page.mapped, page: page}, nil
	}
	for _, page := range a.pages[key] {
		if alloc, ok := page.take(req.Size, align); ok {
			return alloc, nil
		}
	}
	page, err := a.newPage(key, pageSize, host, false)
	if err != nil {
		return allocation{}, err
	}
	a.pages[key] = append(a.pages[key], page)
	alloc, _ := page.take(req.Size, align)
	return alloc, nil
}

func (a *allocator) newPage(key poolKey, size uint64, host, dedicated bool) (*memoryPage, error) {
	memory, err := vk.AllocateMemory(a.device, &vk.MemoryAllocateInfo{SType: vk.StructureTypeMemoryAllocateInfo, AllocationSize: size, MemoryTypeIndex: key.typeIndex})
	if err != nil {
		return nil, fmt.Errorf("allocating %d bytes of GPU memory: %w", size, err)
	}
	page := &memoryPage{memory: memory, size: size, free: []span{{0, size}}, dedicated: dedicated, key: key}
	if host {
		page.mapped, err = vk.MapMemory(a.device, memory, 0, size)
		if err != nil {
			vk.FreeMemory(a.device, memory)
			return nil, err
		}
	}
	return page, nil
}

func (p *memoryPage) take(size, align uint64) (allocation, bool) {
	for i, s := range p.free {
		start := (s.offset + align - 1) / align * align
		end := start + size
		if end > s.offset+s.size {
			continue
		}
		var rest []span
		if start > s.offset {
			rest = append(rest, span{s.offset, start - s.offset})
		}
		if end < s.offset+s.size {
			rest = append(rest, span{end, s.offset + s.size - end})
		}
		p.free = append(p.free[:i], append(rest, p.free[i+1:]...)...)
		p.used++
		alloc := allocation{memory: p.memory, offset: start, size: size, page: p}
		if p.mapped != nil {
			alloc.mapped = unsafe.Add(p.mapped, start)
		}
		return alloc, true
	}
	return allocation{}, false
}

func (p *memoryPage) release(offset, size uint64) {
	i := 0
	for i < len(p.free) && p.free[i].offset < offset {
		i++
	}
	p.free = append(p.free[:i], append([]span{{offset, size}}, p.free[i:]...)...)
	if i+1 < len(p.free) && p.free[i].offset+p.free[i].size == p.free[i+1].offset {
		p.free[i].size += p.free[i+1].size
		p.free = append(p.free[:i+1], p.free[i+2:]...)
	}
	if i > 0 && p.free[i-1].offset+p.free[i-1].size == p.free[i].offset {
		p.free[i-1].size += p.free[i].size
		p.free = append(p.free[:i], p.free[i+1:]...)
	}
	p.used--
}

func (a *allocator) free(alloc allocation) {
	page := alloc.page
	if page == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if page.dedicated {
		a.freePage(page)
		return
	}
	page.release(alloc.offset, alloc.size)
	pages := a.pages[page.key]
	if page.used == 0 && len(pages) > 1 {
		for i, p := range pages {
			if p == page {
				a.pages[page.key] = append(pages[:i], pages[i+1:]...)
				break
			}
		}
		a.freePage(page)
	}
}

func (a *allocator) freePage(page *memoryPage) {
	if page.mapped != nil {
		vk.UnmapMemory(a.device, page.memory)
	}
	vk.FreeMemory(a.device, page.memory)
}

func (a *allocator) destroy() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, pages := range a.pages {
		for _, page := range pages {
			a.freePage(page)
		}
	}
	a.pages = map[poolKey][]*memoryPage{}
}
