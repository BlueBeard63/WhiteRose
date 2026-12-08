package uitest

import "testing"

func TestNodesUseTheContainingFrameOrigin(t *testing.T) {
	for _, tt := range []struct {
		name         string
		frame        Node
		node         Node
		wantX, wantY int
	}{
		{
			name:  "Wayland toplevel with no global position",
			frame: Node{X: 0, Y: 0},
			node:  Node{Name: "Show tags", Role: "menu item", X: 15, Y: 558, W: 188, H: 30},
			wantX: 15, wantY: 558,
		},
		{
			name:  "offset toplevel and popup",
			frame: Node{X: 48, Y: 32},
			node:  Node{Name: "Show tags", Role: "menu item", X: 63, Y: 590, W: 188, H: 30},
			wantX: 15, wantY: 558,
		},
		{
			name:  "negative monitor origin",
			frame: Node{X: -1920, Y: -100},
			node:  Node{Name: "Show tags", Role: "menu item", X: -1905, Y: 458, W: 188, H: 30},
			wantX: 15, wantY: 558,
		},
		{
			name:  "scrolled out of sight stays out of sight",
			frame: Node{X: 48, Y: 32},
			node:  Node{Name: "Earlier row", Role: "list item", X: 63, Y: 2, W: 188, H: 30},
			wantX: 15, wantY: -30,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.node.inWindow(tt.frame)
			if got.X != tt.wantX || got.Y != tt.wantY {
				t.Fatalf("position = %d,%d; want %d,%d", got.X, got.Y, tt.wantX, tt.wantY)
			}
			if got.W != tt.node.W || got.H != tt.node.H || got.Name != tt.node.Name || got.Role != tt.node.Role {
				t.Fatalf("coordinate conversion changed the node: %#v", got)
			}
		})
	}
}
