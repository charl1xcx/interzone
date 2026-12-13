package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"interzone/internal/art"
)

func init() { Commands["desktop"] = Desktop }

// iconSizes are the hicolor sizes desktops look for.
var iconSizes = []int{16, 24, 32, 48, 64, 128, 256, 512}

// Desktop puts interzone in the desktop's app menu: its icon, and an
// entry that opens it in a terminal.
func Desktop(args []string) error {
	fs := flag.NewFlagSet("desktop", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: interzone desktop\n\nAdds interzone to the desktop's app menu, with its icon, for this user.")
	}
	parse(fs, args)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(home, ".local", "share")
	}
	files := map[string][]byte{"applications/interzone.desktop": desktopEntry(exe)}
	for _, n := range iconSizes {
		files[fmt.Sprintf("icons/hicolor/%dx%d/apps/interzone.png", n, n)] = art.Icon(n)
	}
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
	}
	fmt.Println(good.Render("✓"), "interzone is in the app menu:", filepath.Join(dir, "applications", "interzone.desktop"))
	return nil
}

func desktopEntry(exe string) []byte {
	return fmt.Appendf(nil, `[Desktop Entry]
Type=Application
Name=interzone
Comment=Set up and manage your own Matrix server
Exec="%s"
Icon=interzone
Terminal=true
Categories=Network;System;
Keywords=matrix;server;synapse;chat;
`, exe)
}
