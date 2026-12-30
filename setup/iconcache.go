package setup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/11ximi/lite-kit/atomicfile"
)

const (
	iconCachePrefix = "app-icon-"
	iconCacheSuffix = ".ico"
)

var errNoEmbeddedIcon = errors.New("executable has no embedded icon resource")

// IconCacheSystem is an optional System extension implemented on Windows to
// notify Shell (Explorer) when an application's icon or shortcut target updates.
type IconCacheSystem interface {
	NotifyIconChange(paths ...string)
}

// RegistryIconUpdater is an optional System extension that refreshes only the
// Uninstall registry key's DisplayIcon without modifying version or other fields.
type RegistryIconUpdater interface {
	UpdateRegistryIcon(iconPath string) error
}

// RefreshIconCache materializes a content-hashed .ico file next to the installed
// binary whenever the application's icon changes, cleans up stale hashed icons,
// updates existing Desktop / Start Menu shortcuts and DisplayIcon to point to
// the new file, and notifies the OS shell icon cache.
//
// Because Windows Explorer keys its icon cache by (path, index), switching
// shortcuts to a new content-hashed .ico path forces an immediate cache miss
// without restarting Explorer. When the icon hash is unchanged, RefreshIconCache
// is a no-op and returns (false, nil).
func (e *Engine) RefreshIconCache(ctx context.Context, dir string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	cleanDir, err := ValidateInstallDir(dir)
	if err != nil {
		return false, err
	}
	iconFile, changed, err := e.syncHashedIcon(cleanDir)
	if err != nil || iconFile == "" || !changed {
		return false, err
	}

	exe := filepath.Join(cleanDir, e.Cfg.AppExeName)
	notify := []string{exe, iconFile}
	var firstErr error

	for _, kind := range []ShortcutKind{ShortcutDesktop, ShortcutStartMenu} {
		if err := ctx.Err(); err != nil {
			return true, err
		}
		lnk, err := e.Sys.ShortcutPath(kind)
		if err != nil || strings.TrimSpace(lnk) == "" {
			continue
		}
		info, err := os.Lstat(lnk)
		if err != nil || !info.Mode().IsRegular() {
			// Never recreate a shortcut the user chose not to have or deleted.
			continue
		}
		if err := e.Sys.CreateShortcut(lnk, exe, cleanDir, iconFile, e.Cfg.DisplayName); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		notify = append(notify, lnk)
	}

	if reg, ok := e.Sys.(RegistryIconUpdater); ok {
		if err := reg.UpdateRegistryIcon(iconFile); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if shell, ok := e.Sys.(IconCacheSystem); ok {
		shell.NotifyIconChange(notify...)
	}
	return true, firstErr
}

// syncHashedIcon ensures dir contains app-icon-<sha256[:12]>.ico matching the
// current icon bytes and removes any older app-icon-*.ico files.
func (e *Engine) syncHashedIcon(dir string) (string, bool, error) {
	data, err := e.readSourceIconBytes(dir)
	if err != nil {
		if errors.Is(err, errNoEmbeddedIcon) || os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if len(data) == 0 {
		return "", false, nil
	}

	sum := sha256.Sum256(data)
	targetName := iconCachePrefix + hex.EncodeToString(sum[:6]) + iconCacheSuffix
	targetPath := filepath.Join(dir, targetName)

	changed := false
	existing, readErr := os.ReadFile(targetPath)
	if readErr != nil || !bytes.Equal(existing, data) {
		if err := atomicfile.WriteFile(targetPath, data, 0o644); err != nil {
			return "", false, err
		}
		changed = true
	}

	for _, name := range listCachedIconFiles(dir) {
		if !strings.EqualFold(name, targetName) {
			if rmErr := os.Remove(filepath.Join(dir, name)); rmErr == nil {
				changed = true
			}
		}
	}
	return targetPath, changed, nil
}

func (e *Engine) readSourceIconBytes(dir string) ([]byte, error) {
	if strings.TrimSpace(e.Cfg.IconFileName) != "" {
		candidate := filepath.Join(dir, e.Cfg.IconFileName)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return os.ReadFile(candidate)
		}
	}
	exe := filepath.Join(dir, e.Cfg.AppExeName)
	return ExtractPEIcon(exe)
}

func isCachedIconName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, iconCachePrefix) && strings.HasSuffix(lower, iconCacheSuffix) &&
		len(lower) > len(iconCachePrefix)+len(iconCacheSuffix)
}

func listCachedIconFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if isCachedIconName(entry.Name()) {
			out = append(out, entry.Name())
		}
	}
	return out
}

// ExtractPEIcon extracts the primary embedded icon group (RT_GROUP_ICON index 0)
// and its referenced RT_ICON images from a Windows PE executable and packs them
// into a standard .ico byte slice. Pure Go; works on any OS without cgo.
func ExtractPEIcon(exePath string) ([]byte, error) {
	f, err := pe.Open(exePath)
	if err != nil {
		return nil, errNoEmbeddedIcon
	}
	defer f.Close()

	var rsrcDir pe.DataDirectory
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		if len(oh.DataDirectory) > pe.IMAGE_DIRECTORY_ENTRY_RESOURCE {
			rsrcDir = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE]
		}
	case *pe.OptionalHeader64:
		if len(oh.DataDirectory) > pe.IMAGE_DIRECTORY_ENTRY_RESOURCE {
			rsrcDir = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE]
		}
	default:
		return nil, errNoEmbeddedIcon
	}
	if rsrcDir.VirtualAddress == 0 || rsrcDir.Size == 0 {
		return nil, errNoEmbeddedIcon
	}

	rsrcSec, rsrcData, rsrcBaseOff := findResourceSection(f, rsrcDir.VirtualAddress)
	if rsrcSec == nil || rsrcBaseOff >= len(rsrcData) {
		return nil, errNoEmbeddedIcon
	}
	rsrc := rsrcData[rsrcBaseOff:]

	const (
		rtIcon      = 3
		rtGroupIcon = 14
	)

	rootEntries, ok := parseResDir(rsrc, 0)
	if !ok {
		return nil, errNoEmbeddedIcon
	}

	var groupDirOff, iconDirOff uint32
	var hasGroup, hasIcon bool
	for _, ent := range rootEntries {
		if ent.isNamed || !ent.isSubdir {
			continue
		}
		if ent.id == rtGroupIcon && !hasGroup {
			groupDirOff, hasGroup = ent.offset, true
		} else if ent.id == rtIcon && !hasIcon {
			iconDirOff, hasIcon = ent.offset, true
		}
	}
	if !hasGroup || !hasIcon {
		return nil, errNoEmbeddedIcon
	}

	// Primary icon group (index 0): first entry under RT_GROUP_ICON.
	groupEntries, ok := parseResDir(rsrc, groupDirOff)
	if !ok || len(groupEntries) == 0 {
		return nil, errNoEmbeddedIcon
	}
	groupData, ok := readFirstLeafData(f, rsrc, groupEntries[0])
	if !ok || len(groupData) < 6 {
		return nil, errNoEmbeddedIcon
	}

	// Index all RT_ICON entries by integer resource ID.
	iconEntries, ok := parseResDir(rsrc, iconDirOff)
	if !ok || len(iconEntries) == 0 {
		return nil, errNoEmbeddedIcon
	}
	iconImages := make(map[uint16][]byte, len(iconEntries))
	for _, ent := range iconEntries {
		if ent.isNamed || ent.id > 0xFFFF {
			continue
		}
		if img, ok := readFirstLeafData(f, rsrc, ent); ok && len(img) > 0 {
			iconImages[uint16(ent.id)] = img
		}
	}

	return buildICOFromGroup(groupData, iconImages)
}

type resDirEntry struct {
	id       uint32
	isNamed  bool
	isSubdir bool
	offset   uint32
}

func parseResDir(rsrc []byte, off uint32) ([]resDirEntry, bool) {
	if uint64(off)+16 > uint64(len(rsrc)) {
		return nil, false
	}
	numNamed := uint32(binary.LittleEndian.Uint16(rsrc[off+12 : off+14]))
	numID := uint32(binary.LittleEndian.Uint16(rsrc[off+14 : off+16]))
	total := numNamed + numID
	if total == 0 || uint64(off)+16+uint64(total)*8 > uint64(len(rsrc)) {
		return nil, false
	}
	out := make([]resDirEntry, 0, total)
	base := off + 16
	for i := uint32(0); i < total; i++ {
		pos := base + i*8
		nameOrID := binary.LittleEndian.Uint32(rsrc[pos : pos+4])
		dataOff := binary.LittleEndian.Uint32(rsrc[pos+4 : pos+8])
		out = append(out, resDirEntry{
			id:       nameOrID & 0x7FFFFFFF,
			isNamed:  nameOrID&0x80000000 != 0,
			isSubdir: dataOff&0x80000000 != 0,
			offset:   dataOff & 0x7FFFFFFF,
		})
	}
	return out, true
}

func readFirstLeafData(f *pe.File, rsrc []byte, ent resDirEntry) ([]byte, bool) {
	cur := ent
	for depth := 0; depth < 4 && cur.isSubdir; depth++ {
		children, ok := parseResDir(rsrc, cur.offset)
		if !ok || len(children) == 0 {
			return nil, false
		}
		cur = children[0]
	}
	if cur.isSubdir {
		return nil, false
	}
	if uint64(cur.offset)+16 > uint64(len(rsrc)) {
		return nil, false
	}
	rva := binary.LittleEndian.Uint32(rsrc[cur.offset : cur.offset+4])
	size := binary.LittleEndian.Uint32(rsrc[cur.offset+4 : cur.offset+8])
	if size == 0 {
		return nil, false
	}
	return readRVASlice(f, rva, size)
}

func findResourceSection(f *pe.File, rva uint32) (*pe.Section, []byte, int) {
	for _, sec := range f.Sections {
		span := max(sec.VirtualSize, sec.Size)
		if rva >= sec.VirtualAddress && uint64(rva) < uint64(sec.VirtualAddress)+uint64(span) {
			data, err := sec.Data()
			if err != nil {
				return nil, nil, 0
			}
			return sec, data, int(rva - sec.VirtualAddress)
		}
	}
	return nil, nil, 0
}

func readRVASlice(f *pe.File, rva, size uint32) ([]byte, bool) {
	for _, sec := range f.Sections {
		span := max(sec.VirtualSize, sec.Size)
		if rva >= sec.VirtualAddress && uint64(rva)+uint64(size) <= uint64(sec.VirtualAddress)+uint64(span) {
			data, err := sec.Data()
			if err != nil {
				return nil, false
			}
			off := uint64(rva - sec.VirtualAddress)
			if off+uint64(size) > uint64(len(data)) {
				return nil, false
			}
			out := make([]byte, size)
			copy(out, data[off:off+uint64(size)])
			return out, true
		}
	}
	return nil, false
}

func buildICOFromGroup(group []byte, images map[uint16][]byte) ([]byte, error) {
	if len(group) < 6 {
		return nil, errNoEmbeddedIcon
	}
	reserved := binary.LittleEndian.Uint16(group[0:2])
	resType := binary.LittleEndian.Uint16(group[2:4])
	count := int(binary.LittleEndian.Uint16(group[4:6]))
	if reserved != 0 || resType != 1 || count <= 0 || 6+count*14 > len(group) {
		return nil, errNoEmbeddedIcon
	}

	type icoEntry struct {
		meta [8]byte
		img  []byte
	}
	resolved := make([]icoEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 6 + i*14
		id := binary.LittleEndian.Uint16(group[off+12 : off+14])
		img, ok := images[id]
		if !ok || len(img) == 0 {
			continue
		}
		var e icoEntry
		copy(e.meta[:], group[off:off+8])
		e.img = img
		resolved = append(resolved, e)
	}
	if len(resolved) == 0 {
		return nil, errNoEmbeddedIcon
	}

	headerSize := 6 + len(resolved)*16
	totalSize := headerSize
	for _, r := range resolved {
		totalSize += len(r.img)
	}
	buf := make([]byte, 0, totalSize)
	var hdr [6]byte
	binary.LittleEndian.PutUint16(hdr[0:2], 0)
	binary.LittleEndian.PutUint16(hdr[2:4], 1)
	binary.LittleEndian.PutUint16(hdr[4:6], uint16(len(resolved)))
	buf = append(buf, hdr[:]...)

	imgOff := uint32(headerSize)
	for _, r := range resolved {
		var ent [16]byte
		copy(ent[0:8], r.meta[:])
		binary.LittleEndian.PutUint32(ent[8:12], uint32(len(r.img)))
		binary.LittleEndian.PutUint32(ent[12:16], imgOff)
		buf = append(buf, ent[:]...)
		imgOff += uint32(len(r.img))
	}
	for _, r := range resolved {
		buf = append(buf, r.img...)
	}
	if len(buf) != totalSize {
		return nil, fmt.Errorf("unexpected ico length %d != %d", len(buf), totalSize)
	}
	return buf, nil
}
