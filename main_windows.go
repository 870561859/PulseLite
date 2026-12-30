package main

import (
	"os"

	"pulselite/internal/stress"
	"pulselite/internal/ui"
)

const version = "1.3.2"

func main() {
	if stress.WorkerMode() {
		os.Exit(stress.WorkerMain())
	}
	ui.Run(version)
}
