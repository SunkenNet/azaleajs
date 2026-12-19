package client

import "azaleajs/internal/inventory"

// ContainerHandle is an open container (or the player's inventory, id 0),
// as azalea's ContainerHandleRef. Its methods do nothing once another
// container is open.
type ContainerHandle struct {
	id     int32
	client *Client
}

// OpenInventory is a handle to the player's inventory, when no other
// container is open.
func (c *Client) OpenInventory() *ContainerHandle {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.joined == nil || c.joined.inventory.ID != 0 {
		return nil
	}
	return &ContainerHandle{id: 0, client: c}
}

// Menu is a copy of the container's menu.
func (h *ContainerHandle) Menu() (*inventory.Menu, bool) {
	var m *inventory.Menu
	ok := h.client.ViewInventory(func(inv *inventory.Inventory) {
		if inv.ID != h.id {
			return
		}
		if h.id == 0 {
			m = cloneMenu(inv.InventoryMenu)
		} else {
			m = cloneMenu(inv.ContainerMenu)
		}
	})
	return m, ok && m != nil
}
