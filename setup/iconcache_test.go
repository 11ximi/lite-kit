package setup

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type iconTrackingSystem struct {
	fakeSystem
	shortcutIcons map[string]string
	registryIcon  string
	notified      [][]string
}

func (s *iconTrackingSystem) CreateShortcut(lnk, target, workDir, iconPath, description string) error {
	if s.shortcutIcons == nil {
		s.shortcutIcons = map[string]string{}
	}
	s.shortcutIcons[lnk] = iconPath
	return s.fakeSystem.CreateShortcut(lnk, target, workDir, iconPath, description)
}

func (s *iconTrackingSystem) UpdateRegistryIcon(iconPath string) error {
	s.registryIcon = iconPath
	return nil
}

func (s *iconTrackingSystem) NotifyIconChange(paths ...string) {
	cp := append([]string(nil), paths...)
	s.notified = append(s.notified, cp)
}

// buildMinimalPEWithIcon builds a minimal valid PE64 executable containing a
// .rsrc section with one RT_GROUP_ICON (ID 1) referencing two RT_ICON images.
func buildMinimalPEWithIcon(img1, img2 []byte) []byte {
	const (
		dosStubSize = 0x80
		peSigSize   = 4
		coffSize    = 20
		optSize     = 240 // PE32+ OptionalHeader with 16 data directories
		secHdrSize  = 40
		rsrcRVA     = 0x2000
		rsrcFileOff = 0x200
	)

	// Build .rsrc blob first so we know its exact size.
	// Layout inside .rsrc:
	//   Root dir (type): 2 ID entries -> RT_ICON (3), RT_GROUP_ICON (14)
	//   Icon name dir:   2 ID entries -> ID 1, ID 2
	//   Group name dir:  1 ID entry   -> ID 1
	//   Lang dirs:       3 dirs (icon1, icon2, group1), 1 ID entry each (0x0409)
	//   Data entries:    3 IMAGE_RESOURCE_DATA_ENTRY (16 bytes each)
	//   Payloads:        groupData (6 + 2*14 = 34 bytes), img1, img2
	const (
		dirBase        = 0
		rootDirOff     = 0   // 16 + 2*8 = 32
		iconNameOff    = 32  // 16 + 2*8 = 32
		groupNameOff   = 64  // 16 + 1*8 = 24
		icon1LangOff   = 88  // 16 + 1*8 = 24
		icon2LangOff   = 112 // 16 + 1*8 = 24
		groupLangOff   = 136 // 16 + 1*8 = 24
		icon1DataOff   = 160 // 16
		icon2DataOff   = 176 // 16
		groupDataOff   = 192 // 16
		payloadBaseOff = 208
	)

	groupBytes := make([]byte, 6+2*14)
	binary.LittleEndian.PutUint16(groupBytes[0:2], 0) // reserved
	binary.LittleEndian.PutUint16(groupBytes[2:4], 1) // type = icon
	binary.LittleEndian.PutUint16(groupBytes[4:6], 2) // count = 2
	// Entry 1: 16x16, 32bpp, nID = 1
	groupBytes[6+0] = 16
	groupBytes[6+1] = 16
	binary.LittleEndian.PutUint16(groupBytes[6+4:6+6], 1)
	binary.LittleEndian.PutUint16(groupBytes[6+6:6+8], 32)
	binary.LittleEndian.PutUint32(groupBytes[6+8:6+12], uint32(len(img1)))
	binary.LittleEndian.PutUint16(groupBytes[6+12:6+14], 1)
	// Entry 2: 32x32, 32bpp, nID = 2
	groupBytes[20+0] = 32
	groupBytes[20+1] = 32
	binary.LittleEndian.PutUint16(groupBytes[20+4:20+6], 1)
	binary.LittleEndian.PutUint16(groupBytes[20+6:20+8], 32)
	binary.LittleEndian.PutUint32(groupBytes[20+8:20+12], uint32(len(img2)))
	binary.LittleEndian.PutUint16(groupBytes[20+12:20+14], 2)

	groupPayloadOff := uint32(payloadBaseOff)
	img1PayloadOff := groupPayloadOff + uint32(len(groupBytes))
	img2PayloadOff := img1PayloadOff + uint32(len(img1))
	rsrcSize := int(img2PayloadOff) + len(img2)
	rsrcAligned := (rsrcSize + 0x1FF) &^ 0x1FF
	rsrc := make([]byte, rsrcAligned)

	writeDir := func(off int, entries [][2]uint32) {
		binary.LittleEndian.PutUint16(rsrc[off+14:off+16], uint16(len(entries)))
		for i, e := range entries {
			p := off + 16 + i*8
			binary.LittleEndian.PutUint32(rsrc[p:p+4], e[0])
			binary.LittleEndian.PutUint32(rsrc[p+4:p+8], e[1])
		}
	}
	const sub = uint32(0x80000000)
	writeDir(rootDirOff, [][2]uint32{{3, sub | iconNameOff}, {14, sub | groupNameOff}})
	writeDir(iconNameOff, [][2]uint32{{1, sub | icon1LangOff}, {2, sub | icon2LangOff}})
	writeDir(groupNameOff, [][2]uint32{{1, sub | groupLangOff}})
	writeDir(icon1LangOff, [][2]uint32{{0x0409, icon1DataOff}})
	writeDir(icon2LangOff, [][2]uint32{{0x0409, icon2DataOff}})
	writeDir(groupLangOff, [][2]uint32{{0x0409, groupDataOff}})

	writeDataEntry := func(off int, payloadOff uint32, size int) {
		binary.LittleEndian.PutUint32(rsrc[off:off+4], rsrcRVA+payloadOff)
		binary.LittleEndian.PutUint32(rsrc[off+4:off+8], uint32(size))
	}
	writeDataEntry(icon1DataOff, img1PayloadOff, len(img1))
	writeDataEntry(icon2DataOff, img2PayloadOff, len(img2))
	writeDataEntry(groupDataOff, groupPayloadOff, len(groupBytes))

	copy(rsrc[groupPayloadOff:], groupBytes)
	copy(rsrc[img1PayloadOff:], img1)
	copy(rsrc[img2PayloadOff:], img2)

	// Assemble PE64 image.
	total := rsrcFileOff + len(rsrc)
	peBuf := make([]byte, total)
	peBuf[0], peBuf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(peBuf[0x3C:0x40], dosStubSize)

	pos := dosStubSize
	copy(peBuf[pos:pos+4], []byte{'P', 'E', 0, 0})
	pos += peSigSize

	// COFF header
	binary.LittleEndian.PutUint16(peBuf[pos+0:pos+2], 0x8664) // IMAGE_FILE_MACHINE_AMD64
	binary.LittleEndian.PutUint16(peBuf[pos+2:pos+4], 1)      // NumberOfSections
	binary.LittleEndian.PutUint16(peBuf[pos+16:pos+18], optSize)
	binary.LittleEndian.PutUint16(peBuf[pos+18:pos+20], 0x0022)
	pos += coffSize

	// PE32+ OptionalHeader
	binary.LittleEndian.PutUint16(peBuf[pos+0:pos+2], 0x20B)  // PE32+
	binary.LittleEndian.PutUint32(peBuf[pos+108:pos+112], 16) // NumberOfRvaAndSizes
	// DataDirectory[2] = Resource Table (offset 112 + 2*8 = 128)
	binary.LittleEndian.PutUint32(peBuf[pos+128:pos+132], rsrcRVA)
	binary.LittleEndian.PutUint32(peBuf[pos+132:pos+136], uint32(rsrcSize))
	pos += optSize

	// .rsrc Section header
	copy(peBuf[pos:pos+8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint32(peBuf[pos+8:pos+12], uint32(rsrcSize))
	binary.LittleEndian.PutUint32(peBuf[pos+12:pos+16], rsrcRVA)
	binary.LittleEndian.PutUint32(peBuf[pos+16:pos+20], uint32(len(rsrc)))
	binary.LittleEndian.PutUint32(peBuf[pos+20:pos+24], rsrcFileOff)
	binary.LittleEndian.PutUint32(peBuf[pos+36:pos+40], 0x40000040)

	copy(peBuf[rsrcFileOff:], rsrc)
	return peBuf
}

func TestExtractPEIcon(t *testing.T) {
	dir := t.TempDir()
	img1 := []byte("\x89PNG\r\n\x1a\nicon-16-v1")
	img2 := []byte("\x89PNG\r\n\x1a\nicon-32-v1-larger")
	exe := filepath.Join(dir, "LiteApp.exe")
	if err := os.WriteFile(exe, buildMinimalPEWithIcon(img1, img2), 0o755); err != nil {
		t.Fatal(err)
	}

	ico, err := ExtractPEIcon(exe)
	if err != nil {
		t.Fatalf("ExtractPEIcon failed: %v", err)
	}
	if len(ico) < 6+2*16 {
		t.Fatalf("ico too short: %d", len(ico))
	}
	if binary.LittleEndian.Uint16(ico[0:2]) != 0 || binary.LittleEndian.Uint16(ico[2:4]) != 1 || binary.LittleEndian.Uint16(ico[4:6]) != 2 {
		t.Fatalf("unexpected ICO header: %x", ico[:6])
	}
	size1 := binary.LittleEndian.Uint32(ico[6+8 : 6+12])
	off1 := binary.LittleEndian.Uint32(ico[6+12 : 6+16])
	size2 := binary.LittleEndian.Uint32(ico[22+8 : 22+12])
	off2 := binary.LittleEndian.Uint32(ico[22+12 : 22+16])
	if !bytes.Equal(ico[off1:off1+size1], img1) || !bytes.Equal(ico[off2:off2+size2], img2) {
		t.Fatalf("extracted payloads mismatch")
	}

	// Non-PE binary returns errNoEmbeddedIcon gracefully.
	nonPE := filepath.Join(dir, "plain.exe")
	if err := os.WriteFile(nonPE, []byte("not a pe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractPEIcon(nonPE); err != errNoEmbeddedIcon {
		t.Fatalf("expected errNoEmbeddedIcon, got %v", err)
	}
}

func TestInstallRepairAndUninstallSyncsHashedIconCache(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "payload")
	dst := filepath.Join(root, "installed")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	peV1 := buildMinimalPEWithIcon([]byte("png-16-v1"), []byte("png-32-v1"))
	peV2 := buildMinimalPEWithIcon([]byte("png-16-v2-blue"), []byte("png-32-v2-blue"))
	if err := os.WriteFile(filepath.Join(src, "LiteApp.exe"), peV1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(src, []string{"LiteApp.exe"}); err != nil {
		t.Fatal(err)
	}

	sys := &iconTrackingSystem{
		fakeSystem: fakeSystem{
			defaultDir:  filepath.Join(root, "shortcuts"),
			existingDir: dst,
		},
	}
	eng := New(Config{
		AppExeName:     "LiteApp.exe",
		DisplayName:    "Lite App",
		InstallDirName: "LiteApp",
		Identifier:     "io.lite-app.desktop",
		Version:        "0.6.17",
	}, sys)

	// 1. Fresh install writes app-icon-<hash1>.ico, points registry & shortcuts to it, and notifies shell.
	if err := eng.Install(context.Background(), Options{
		Mode:      ModeInstall,
		Source:    src,
		Dir:       dst,
		Desktop:   true,
		StartMenu: true,
	}, nil); err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	cachedV1 := listCachedIconFiles(dst)
	if len(cachedV1) != 1 {
		t.Fatalf("expected 1 hashed icon after install, got %v", cachedV1)
	}
	iconPathV1 := filepath.Join(dst, cachedV1[0])
	if sys.registryInfo == nil || sys.registryInfo.Icon != iconPathV1 {
		t.Fatalf("registry Icon = %v, want %s", sys.registryInfo, iconPathV1)
	}
	deskLnk, _ := sys.ShortcutPath(ShortcutDesktop)
	startLnk, _ := sys.ShortcutPath(ShortcutStartMenu)
	if sys.shortcutIcons[deskLnk] != iconPathV1 || sys.shortcutIcons[startLnk] != iconPathV1 {
		t.Fatalf("shortcuts did not point to hashed icon %s: %+v", iconPathV1, sys.shortcutIcons)
	}
	if len(sys.notified) != 1 {
		t.Fatalf("expected 1 shell notification after install, got %d", len(sys.notified))
	}

	// 2. RepairInstallation with unchanged icon is a complete no-op.
	exe := filepath.Join(dst, "LiteApp.exe")
	sys.notified = nil
	sys.registryIcon = ""
	if err := eng.RepairInstallation(context.Background(), exe); err != nil {
		t.Fatalf("RepairInstallation (no-op) failed: %v", err)
	}
	if len(sys.notified) != 0 || sys.registryIcon != "" {
		t.Fatalf("unchanged icon should not refresh shell/registry: notified=%v regIcon=%q", sys.notified, sys.registryIcon)
	}

	// 3. Simulate user deleting Desktop shortcut, then auto-update replacing LiteApp.exe with peV2.
	if err := os.Remove(deskLnk); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, peV2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := eng.RepairInstallation(context.Background(), exe); err != nil {
		t.Fatalf("RepairInstallation (after update) failed: %v", err)
	}
	cachedV2 := listCachedIconFiles(dst)
	if len(cachedV2) != 1 || cachedV2[0] == cachedV1[0] {
		t.Fatalf("expected new single hashed icon replacing %v, got %v", cachedV1, cachedV2)
	}
	iconPathV2 := filepath.Join(dst, cachedV2[0])
	if _, err := os.Stat(deskLnk); !os.IsNotExist(err) {
		t.Fatalf("RepairInstallation must not recreate user-deleted desktop shortcut")
	}
	if sys.shortcutIcons[startLnk] != iconPathV2 {
		t.Fatalf("start menu shortcut icon = %q, want %q", sys.shortcutIcons[startLnk], iconPathV2)
	}
	if sys.registryIcon != iconPathV2 {
		t.Fatalf("DisplayIcon = %q, want %q", sys.registryIcon, iconPathV2)
	}
	if len(sys.notified) != 1 {
		t.Fatalf("expected 1 shell notification after icon change, got %d", len(sys.notified))
	}

	// 4. Uninstall cleans up hashed icon and removes install dir completely.
	if err := eng.Uninstall(context.Background(), Options{Dir: dst}, nil); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("expected install dir removed after uninstall, err=%v", err)
	}
}

func TestRefreshIconCacheWithExplicitIconFileName(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "installed")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "LiteClip.exe"), []byte("dummy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "LiteClip.ico"), []byte("ico-bytes-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := &iconTrackingSystem{fakeSystem: fakeSystem{defaultDir: filepath.Join(root, "sc")}}
	eng := New(Config{
		AppExeName:     "LiteClip.exe",
		DisplayName:    "Lite Clip",
		InstallDirName: "LiteClip",
		IconFileName:   "LiteClip.ico",
	}, sys)

	changed, err := eng.RefreshIconCache(context.Background(), dst)
	if err != nil || !changed {
		t.Fatalf("RefreshIconCache v1 = (%v, %v), want (true, nil)", changed, err)
	}
	files := listCachedIconFiles(dst)
	if len(files) != 1 || !strings.HasPrefix(files[0], iconCachePrefix) {
		t.Fatalf("unexpected cached icons: %v", files)
	}
	// Repeat with same .ico -> no-op.
	changed, err = eng.RefreshIconCache(context.Background(), dst)
	if err != nil || changed {
		t.Fatalf("RefreshIconCache repeat = (%v, %v), want (false, nil)", changed, err)
	}
}
