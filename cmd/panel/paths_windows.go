package main

import (
	"os"
	"path/filepath"
)

func defaultDataDir() string {
	if programData := os.Getenv("ProgramData"); programData != "" {
		return filepath.Join(programData, "MoServerPanel")
	}
	return `C:\ProgramData\MoServerPanel`
}
