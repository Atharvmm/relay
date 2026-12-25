package launcher

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed Relay.icns
var icon []byte

const plist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.relay.desktop</string>
<key>CFBundleName</key><string>Relay</string>
<key>CFBundleExecutable</key><string>Relay</string>
<key>CFBundleIconFile</key><string>Relay.icns</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSUIElement</key><true/>
</dict></plist>
`

func Install() error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("Desktop launcher requires macOS")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return install(filepath.Join(home, "Desktop"), exe)
}

func install(desktop, exe string) error {
	bundle := filepath.Join(desktop, "Relay.app")
	contents := filepath.Join(bundle, "Contents")
	script := filepath.Join(contents, "MacOS", "Relay")
	command := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' ui\n"
	if err := os.Mkdir(bundle, 0755); err != nil {
		if !os.IsExist(err) {
			return err
		}
		for path, expected := range map[string][]byte{filepath.Join(contents, "Info.plist"): []byte(plist), script: []byte(command), filepath.Join(contents, "Resources", "Relay.icns"): icon} {
			data, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(data, expected) {
				return fmt.Errorf("Relay.app already exists on your Desktop. Move it aside to create a new icon")
			}
		}
		return nil
	}
	for _, dir := range []string{filepath.Dir(script), filepath.Join(contents, "Resources")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(script, []byte(command), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(contents, "Resources", "Relay.icns"), icon, 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0644)
}
