//go:build !darwin

package panel

import "fmt"

// Only the AppKit host currently has a window-level drop bridge. Other
// platforms keep the file picker / clipboard-path gesture as the supported
// way to attach a file; the caller shows dropHint() as a fallback notice.
func installWindowDropTarget(func([]string)) error {
	return fmt.Errorf("当前平台没有窗口拖放桥接")
}
