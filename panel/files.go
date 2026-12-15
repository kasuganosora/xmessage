package panel

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kasuganosora/ui/widget"
)

// diskFileSource exposes one directory tree to the ui library's FilePicker.
// The picker uses "/" as its virtual root; mapping that to a single base
// directory keeps the browser from walking the whole filesystem, and path
// validation blocks ".." escaping that root.
type diskFileSource struct {
	root string
}

func newDiskFileSource() diskFileSource {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return diskFileSource{root: home}
}

func (d diskFileSource) local(virtual string) (string, error) {
	clean := strings.TrimPrefix(filepath.ToSlash(virtual), "/")
	for _, part := range strings.Split(clean, "/") {
		if part == ".." || part == "" && clean != "" {
			return "", fmt.Errorf("非法路径: %q", virtual)
		}
	}
	full := filepath.Join(d.root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(d.root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("路径超出允许范围")
	}
	return full, nil
}

func (d diskFileSource) List(virtual string) ([]widget.FileEntry, error) {
	full, err := d.local(virtual)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	out := make([]widget.FileEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			out = append(out, widget.FileEntry{Name: name, Dir: true})
		} else if e.Type().IsRegular() {
			out = append(out, widget.FileEntry{Name: name})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// downloadTarget picks a non-clobbering name in the user's Downloads folder.
func downloadTarget(filename string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	base := filepath.Base(filename)
	if base == "." || base == string(filepath.Separator) || base == "" {
		base = "attachment"
	}
	base = strings.ReplaceAll(base, string(filepath.Separator), "_")
	path := filepath.Join(dir, base)
	for i := 1; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path, nil
		} else if err != nil {
			return "", err
		}
		ext := filepath.Ext(base)
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(base, ext), i, ext))
		if i > 999 {
			return "", fmt.Errorf("同名文件过多")
		}
	}
}
