package platform

// MinWindowsMaterialBuild is Windows 11 22H2 (build 22621), the first Windows
// release with stable DWM backdrop vibrancy materials (Acrylic/Mica/Tabbed).
const MinWindowsMaterialBuild uint32 = 22621

// SupportsSystemMaterialFor reports whether the given OS and Windows build number
// provide native window backdrop vibrancy (macOS or Windows 11 22H2+).
func SupportsSystemMaterialFor(goos string, windowsBuild uint32) bool {
	return goos == "darwin" || (goos == "windows" && windowsBuild >= MinWindowsMaterialBuild)
}

// SupportsSystemMaterial reports whether the current OS supports native window vibrancy.
func SupportsSystemMaterial() bool {
	return SupportsSystemMaterialFor(currentGOOS(), WindowsBuildNumber())
}
