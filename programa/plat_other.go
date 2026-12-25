//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
)

func quiet(c *exec.Cmd)               {}
func openBrowser(url string)          {}
func keepAwake()                      {}
func autostart() bool                 { return false }
func setAutostart(on bool) error      { return nil }
func alert(title, text string)        {}
func runTray(url string, quit func()) { select {} }

func dataDir() string {
	if d := os.Getenv("BYCINE_DATOS"); d != "" {
		return d
	}
	h, _ := os.UserConfigDir()
	return filepath.Join(h, "ByCine")
}

func roots() []Place {
	h, _ := os.UserHomeDir()
	return []Place{{"Inicio", h}, {"/", "/"}}
}

func volumeID(path string) string { return "" }
func drives() []string            { return nil }
