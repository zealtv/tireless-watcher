package main

import (
	"fmt"
	"github.com/zealtv/tireless-watcher/internal/canvas"
	"os"
)

func main() {
	if e := canvas.Run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
